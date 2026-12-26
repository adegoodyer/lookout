package http

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/statefile"
)

// historyServer has n changes saved, the newest called "change <n>".
func historyServer(t *testing.T, n int) *Server {
	t.Helper()
	s := worktreeServer(t)
	path := filepath.Join(t.TempDir(), "activity.json")
	var events []board.Event
	for i := n; i > 0; i-- {
		events = append(events, board.Event{ID: uint64(i), Time: time.Now().Add(time.Duration(i-n) * 24 * time.Hour), Kind: "commit", Repo: "example", Text: fmt.Sprintf("change %d.", i)}) //nolint:gosec // small and positive
	}
	if err := statefile.Save(path, map[string]any{"days": 365, "last_id": n, "events": events}); err != nil {
		t.Fatal(err)
	}
	if err := s.opts.Boards.(*board.Live).Remember(path); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestActivityPages(t *testing.T) {
	s := historyServer(t, 120)
	body := func(path string) string { return get(t, s, "localhost:8686", path).Body.String() }
	contains(t, "first", body("/activity"), "change 120.", "change 71.", "Page 1 of 3", "changes 1 to 50 of 120", `href="/activity?page=2"`, "for a year")
	if b := body("/activity"); strings.Contains(b, "change 70.") || strings.Contains(b, `rel="prev"`) {
		t.Error("the first page has more than 50, or a page before it")
	}
	contains(t, "last", body("/activity?page=3"), "change 20.", "change 1.", "changes 101 to 120 of 120")
	if strings.Contains(body("/activity?page=3"), `rel="next"`) {
		t.Error("the last page has one after it")
	}
	for _, odd := range []string{"0", "-4", "x", ""} {
		contains(t, "page="+odd, body("/activity?page="+odd), "Page 1 of 3")
	}
	contains(t, "past the end", body("/activity?page=99"), "Page 3 of 3")
}

func TestHowLongActivityIsKept(t *testing.T) {
	s := historyServer(t, 40)
	const own = "http://127.0.0.1:8686"
	contains(t, "settings", get(t, s, "localhost:8686", "/settings").Body.String(), `<option value="365" selected>a year</option>`)
	send := func(origin, csrf, days string) int {
		return postSync(s, "/settings/activity", origin, url.Values{"csrf": {csrf}, "days": {days}}).Code
	}
	if c := send(own, "wrong", "7"); c != http.StatusForbidden {
		t.Errorf("a wrong token: %d", c)
	}
	if c := send("http://evil.example", s.csrf, "7"); c != http.StatusForbidden {
		t.Errorf("another site: %d", c)
	}
	for _, odd := range []string{"8", "-1", "", "all"} {
		if c := send(own, s.csrf, odd); c != http.StatusBadRequest {
			t.Errorf("days=%q: %d", odd, c)
		}
	}
	if n := len(s.opts.Boards.Events()); n != 40 {
		t.Fatalf("a refused form left %d events", n)
	}
	if c := send(own, s.csrf, "7"); c != http.StatusSeeOther {
		t.Errorf("7 days: %d", c)
	}
	if n := len(s.opts.Boards.Events()); n != 7 && n != 8 {
		t.Errorf("%d events in 7 days, one a day", n)
	}
}

func TestDismissNeedsTheForm(t *testing.T) {
	s := worktreeServer(t)
	o := s.opts
	o.Sessions = running{}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	const own = "http://127.0.0.1:8686"
	if c := postSync(s, "/sessions/a/dismiss", own, url.Values{}).Code; c != http.StatusForbidden {
		t.Errorf("without the token: %d", c)
	}
	if c := postSync(s, "/sessions/a/dismiss", own, url.Values{"csrf": {s.csrf}}).Code; c != http.StatusSeeOther {
		t.Errorf("with it: %d", c)
	}
}

func TestActivityFilters(t *testing.T) {
	s := worktreeServer(t)
	now := time.Now()
	path := filepath.Join(t.TempDir(), "activity.json")
	events := []board.Event{
		{Time: now, Kind: "step-done", Repo: "example", Project: "ledger", Text: "a step."},
		{Time: now, Kind: "doc-changed", Repo: "example", Project: "ledger", Text: "a doc."},
		{Time: now, Kind: "adr-status", Repo: "example", Project: "other", Text: "a decision."},
		{Time: now, Kind: "commit", Repo: "example", Text: "a commit."},
	}
	if err := statefile.Save(path, map[string]any{"days": 90, "events": events}); err != nil {
		t.Fatal(err)
	}
	if err := s.opts.Boards.(*board.Live).Remember(path); err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{
		"/activity":                                         "a step. a doc. a decision. a commit.",
		"/activity?change=progress":                         "a step.",
		"/activity?change=git":                              "a commit.",
		"/activity?project=example%2Fledger":                "a step. a doc.",
		"/activity?project=example":                         "a commit.",
		"/activity?project=example%2Fledger&change=docs":    "a doc.",
		"/activity?project=example%2Fother&change=progress": "",
		"/activity?project=nobody&change=nothing":           "a step. a doc. a decision. a commit.",
		"/?change=decisions":                                "a decision.",
		"/p/example/ledger?change=docs":                     "a doc.",
	} {
		body := get(t, s, "localhost:8686", url).Body.String()
		for _, e := range events {
			if strings.Contains(body, e.Text) != strings.Contains(want, e.Text) {
				t.Errorf("%s: %q shown %v", url, e.Text, !strings.Contains(want, e.Text))
			}
		}
	}
	contains(t, "both filters stay", get(t, s, "localhost:8686", "/activity?project=example%2Fledger").Body.String(), `href="/activity?change=docs&amp;project=example%2Fledger"`)
}
