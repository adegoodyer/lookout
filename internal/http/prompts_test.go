package http

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/prompts"
	"github.com/adegoodyer/overwatch/internal/sessions"
)

type asking struct {
	open  []prompts.Prompt
	given *[]string
}

func (a asking) Current() []prompts.Prompt { return a.open }
func (a asking) Answer(id string, allow bool) (bool, error) {
	*a.given = append(*a.given, id+map[bool]string{true: " allowed", false: " denied"}[allow])
	return true, nil
}

func (a asking) Reply(id string, replies []prompts.Reply) (bool, error) {
	*a.given = append(*a.given, fmt.Sprintf("%s %v", id, replies))
	return true, nil
}

func TestAnsweringQuestions(t *testing.T) {
	s, _ := tokenServer(t)
	o := s.opts
	var given []string
	opts := []prompts.Option{{Label: "Red", Description: "warm"}, {Label: "Blue"}}
	o.Sessions = running{{ID: "a", State: sessions.Busy, Since: time.Now()}}
	o.Prompts = asking{[]prompts.Prompt{
		{ID: "p1", Session: "a", Questions: []prompts.Question{{Question: "Which <colour>?", Options: opts}}},
		{ID: "p2", Session: "a", Questions: []prompts.Question{{Question: "One?", Options: opts}, {Question: "Many?", Multi: true, Options: opts}}},
	}, &given}
	o.Web = nil
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	in := &http.Cookie{Name: cookieName, Value: s.auth.session}
	contains(t, "the page", httptestGet(s, "/", in), "waiting for an answer", "Which &lt;colour&gt;?", `name="q0" value="1"><b>Blue</b>`, `type="checkbox" name="q1"`, "Not now")
	send := func(id, form string) int {
		v, _ := url.ParseQuery(form)
		v.Set("csrf", s.csrf)
		v.Set("answer", "reply")
		return post(t, s, "/prompts/"+id, "http://overwatch.lan:8686", v, in).Code
	}
	for _, wrong := range []string{"p1 ", "p1 q0=x", "p1 t0=+", "p1 quick=9", "p1 quick=x", "p2 q0=1"} {
		id, form, _ := strings.Cut(wrong, " ")
		if c := send(id, form); c != http.StatusBadRequest {
			t.Errorf("%q: %d", wrong, c)
		}
	}
	for _, right := range []string{"p1 q0=1", "p1 q0=1&t0=green", "p1 quick=1", "p2 q0=0&q1=0&q1=1&t1=more", "p2 quick=2", "gone q0=1"} {
		id, form, _ := strings.Cut(right, " ")
		if c := send(id, form); c != http.StatusSeeOther {
			t.Errorf("%q: %d", right, c)
		}
	}
	want := "p1 [{[1] }]|p1 [{[] green}]|p1 [{[] Not now}]|p2 [{[0] } {[0 1] more}]|p2 [{[] Explain more before I decide} {[] Explain more before I decide}]|gone []"
	if got := strings.Join(given, "|"); got != want {
		t.Errorf("given\n%s\nwant\n%s", got, want)
	}
}

func TestAnsweringPrompts(t *testing.T) {
	s, logs := tokenServer(t)
	o := s.opts
	var given []string
	o.Sessions = running{{ID: "a", Name: "Busy one", State: sessions.Busy, Since: time.Now()}}
	o.Prompts = asking{[]prompts.Prompt{
		{ID: "p1", Session: "a", Tool: "Bash", Since: time.Now(), Fields: []prompts.Field{{Name: "command", Value: "rm -r <old>"}}},
		{ID: "p2", Session: "a", Tool: "Write", Since: time.Now(), TooLong: true},
	}, &given}
	o.Web = nil
	bare := o
	bare.Token = ""
	if _, err := New(bare); err == nil {
		t.Error("prompts can be answered without a token")
	}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	const own = "http://overwatch.lan:8686"
	in := &http.Cookie{Name: cookieName, Value: s.auth.session}
	allow := url.Values{"csrf": {s.csrf}, "answer": {"allow"}}
	if c := post(t, s, "/prompts/p1", own, allow, nil).Code; c != http.StatusUnauthorized {
		t.Errorf("not signed in: %d", c)
	}
	if c := post(t, s, "/prompts/p1", "http://evil.example", allow, in).Code; c != http.StatusForbidden {
		t.Errorf("another site: %d", c)
	}
	if c := post(t, s, "/prompts/p1", own, url.Values{"answer": {"allow"}}, in).Code; c != http.StatusForbidden {
		t.Errorf("no form token: %d", c)
	}
	if c := post(t, s, "/prompts/p1", own, url.Values{"csrf": {s.csrf}, "answer": {"yes"}}, in).Code; c != http.StatusBadRequest {
		t.Errorf("neither allow nor deny: %d", c)
	}
	if len(given) != 0 {
		t.Fatalf("a refused form answered: %v", given)
	}
	r := httptestGet(s, "/", in)
	contains(t, "the page", r, "waiting for permission", "rm -r &lt;old&gt;", "Allow once", "too long to show in full")
	if strings.Count(r, "Allow once") != 1 {
		t.Error("a prompt that isn't shown whole can be allowed")
	}
	for _, a := range []string{"allow", "deny"} {
		if c := post(t, s, "/prompts/p1", own, url.Values{"csrf": {s.csrf}, "answer": {a}}, in).Code; c != http.StatusSeeOther {
			t.Errorf("%s: %d", a, c)
		}
	}
	if strings.Join(given, ",") != "p1 allowed,p1 denied" {
		t.Errorf("given: %v", given)
	}
	if strings.Contains(logs.String(), "rm -r") {
		t.Error("the log has the command")
	}
}
