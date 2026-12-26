package http

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/sessions"
)

type running []sessions.Session

func (r running) Current() []sessions.Session  { return r }
func (r running) Dismiss(string) (bool, error) { return true, nil }

// UAT 4.21: the home page has the sessions that need the reader first, each with its project, and the projects without one.
func TestSessionsPage(t *testing.T) {
	s := worktreeServer(t)
	root := ""
	for _, c := range s.opts.Boards.Current().Checkouts {
		if c.Repo == "example" && c.Name == "" {
			root = c.Path
		}
	}
	at := func(min int) time.Time { return time.Now().Add(time.Duration(min-60) * time.Minute) }
	s.opts.Sessions = running{
		{ID: "a", Name: "Just finished", State: sessions.Idle, Since: at(30), Path: filepath.Join(root, "apps/ledger/main.go"), Last: "Done <b>now</b>."},
		{ID: "b", Name: "Asked long ago", State: sessions.Idle, Since: at(10), Path: filepath.Join(root, ".worktrees/feature-certs/apps/ledger"), Last: "Merge it?", Asks: true},
		{ID: "c", Name: "Stuck", State: sessions.Waiting, For: "permission", Since: at(40), Path: "/somewhere/else"},
		{ID: "d", Name: "Hard at it", State: sessions.Busy, Since: at(5), Path: root},
		{ID: "e", Name: "Tests going", State: sessions.Idle, Since: at(20), Running: 2},
		{ID: "f", Name: "Left yesterday", State: sessions.Idle, Since: at(-600)},
		{ID: "g", Name: "Never heard from", State: sessions.Idle, Since: at(35), Seeded: true},
		{ID: "h", Name: "Just cleared", State: sessions.Idle, Since: at(59), Empty: true},
	}
	page := func(url string) string { return get(t, s, "localhost:8686", url).Body.String() }
	for url, want := range map[string][]string{
		"/": {"<title>(2) Sessions - Overwatch</title>", `<h1 class="page-title">Sessions</h1>`,
			"Stuck", "waiting for permission", "Asked long ago", "asked you something", "Just finished", "Never heard from", "idle, may have agents",
			"Hard at it", "Tests going", "2 tasks still running", "2 quiet sessions", "Just cleared", "empty chat", "Left yesterday", `action="/sessions/f/dismiss"`},
		"/?open=b":            {`data-card="b" data-chosen`, `<h2>Asked long ago</h2>`, `href="/p/example/ledger?v=feature-certs"`, "Merge it?"},
		"/?open=a":            {`<h2>Just finished</h2>`, "Done &lt;b&gt;now&lt;/b&gt;."},
		"/?open=f":            {`data-keep="quiet" open>`, `<h2>Left yesterday</h2>`},
		"/?open=c":            {`aria-expanded="true"`, `<h2>Stuck</h2>`, "Answer it in its terminal."},
		"/?open=gone&hours=9": {`data-hours="4"`},
	} {
		body, last := page(url), -1
		for _, w := range want {
			i := strings.Index(body, w)
			if i <= last {
				t.Errorf("%s: %q is missing or out of its place", url, w)
			}
			last = max(last, i)
		}
	}
	b := page("/")
	if strings.Contains(b, `class="card`) {
		t.Error("a card is open that nobody opened and that has nothing to answer")
	}
	if strings.Contains(b, "/sessions/d/dismiss") || strings.Contains(b, "/sessions/e/dismiss") {
		t.Error("a session that is still working can be dismissed")
	}
	if strings.Contains(b[strings.Index(b, `id="free-h"`):], "<b>ledger</b>") {
		t.Error("ledger has two sessions, so it is being worked on")
	}
	contains(t, "a session's link keeps the filter", page("/?change=docs"), `href="/?change=docs&amp;open=a"`)
	contains(t, "Your steps", get(t, s, "localhost:8686", "/steps").Body.String(), `<h1 class="page-title">Your steps</h1>`)
	s.opts.Sessions = nil
	contains(t, "home without sessions", get(t, s, "localhost:8686", "/").Body.String(), `<h1 class="page-title">Your steps</h1>`)
}

// UAT 4.36: a session's timeline is what it did in the hours shown, up to now.
func TestTimeline(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ago := func(min int) time.Time { return now.Add(-time.Duration(min) * time.Minute) }
	four := scale{Hours: 4, Now: now}
	w := work{Session: sessions.Session{State: sessions.Idle, Since: ago(24), Trail: []sessions.Turn{
		{State: "busy", At: ago(600)}, {State: "waiting", At: ago(500)}, {State: "busy", At: ago(300)}, {State: "waiting", At: ago(120)}, {State: "busy", At: ago(96)}, {State: "idle", At: ago(24)},
	}}}
	got := ""
	for _, b := range four.bars(w) {
		got += b.State + " " + b.X + "+" + b.Width + " "
	}
	if want := "busy 0.00+500.00 waiting 500.00+100.00 busy 600.00+300.00 idle 900.00+100.00 "; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got, want := four.told(w), "In the last 4 h it worked for 192 min and waited for you for 24 min."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// a session the hook has said nothing about yet has what is known: its state, and since when
	if b := four.bars(work{Session: sessions.Session{State: sessions.Busy, Since: ago(60)}}); len(b) != 1 || b[0].X != "750.00" || !b[0].To.IsZero() {
		t.Errorf("got %+v", b)
	}
	// a prompt that has just come is waiting, whatever the last turn says
	if b := four.bars(work{Session: sessions.Session{State: sessions.Waiting, Since: ago(1), Trail: []sessions.Turn{{State: "busy", At: ago(60)}}}}); len(b) != 2 || b[1].State != sessions.Waiting {
		t.Errorf("got %+v", b)
	}
}

func TestWithin(t *testing.T) {
	for path, want := range map[string]bool{"/a/b": true, "/a/b/c": true, "/a/bc": false, "/a": false, "": false, "/a/b/../c": false} {
		if within("/a/b", path) != want {
			t.Errorf("%q in /a/b: want %v", path, want)
		}
	}
}

// Only a link to a window is made from what a session's file says, and the chat's own link only beside one.
func TestSessionLinks(t *testing.T) {
	for link, want := range map[string]bool{
		"vscode://file/home/me/src/":                             true,
		"vscode://vscode-remote/wsl+Ubuntu-24.04/home/me/a%20b/": true,
		"":                                       false,
		"javascript:alert(1)":                    false,
		"vscode://some.extension/run?x=1":        false,
		"vscode://file/home/me/?windowId=_blank": false,
	} {
		w := work{Session: sessions.Session{ID: "a-1", Link: link}}
		if got := w.WindowURL() != ""; got != want {
			t.Errorf("%q: a link is %v", link, got)
		}
	}
	s := worktreeServer(t)
	s.opts.Sessions = running{{ID: "a-1", Name: "Muted", State: sessions.Waiting, For: "an answer", Since: time.Now(), Window: "VS Code: src", Link: "vscode://file/home/me/src/", Muted: true}}
	contains(t, "a session kept out", get(t, s, "localhost:8686", "/?open=a-1").Body.String(), `href="vscode://file/home/me/src/" data-chat="vscode://anthropic.claude-code/open?session=a-1"`, "Answer it in VS Code. This session has touched a folder you keep out")
}
