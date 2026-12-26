package http

import (
	"bufio"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/version"
)

// moving is a board the test can change.
type moving struct {
	boards
	seq chan uint64
	at  uint64
	ch  chan struct{}
}

func (m *moving) Seq() uint64 {
	select {
	case m.at = <-m.seq:
	default:
	}
	return m.at
}
func (m *moving) Subscribe() (<-chan struct{}, func()) { return m.ch, func() {} }

// UAT 2.9 (the server's half): a page gets an event for each change and at once when it is behind; the headers stop
// anything holding it back; shutdown ends it.
func TestStream(t *testing.T) {
	m := &moving{boards: boards{&board.Board{}}, seq: make(chan uint64, 1), ch: make(chan struct{}, 1)}
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	s, err := New(Options{Version: version.Info{}, Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed, Web: testWeb(t), Boards: m})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Config.WriteTimeout, srv.Config.ReadTimeout = 300*time.Millisecond, 300*time.Millisecond // the stream outlives both
	srv.Start()
	defer srv.Close()
	open := func(seen, last string) (*http.Response, <-chan string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events?seen="+seen, nil)
		if last != "" {
			req.Header.Set("Last-Event-ID", last)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		lines := make(chan string, 50)
		go func() {
			defer close(lines)
			for sc := bufio.NewScanner(res.Body); sc.Scan(); {
				if strings.HasPrefix(sc.Text(), "id: ") {
					lines <- strings.TrimPrefix(sc.Text(), "id: ")
				}
			}
		}()
		return res, lines
	}
	next := func(ids <-chan string) string {
		select {
		case id := <-ids:
			return id
		case <-time.After(time.Second):
			return "nothing"
		}
	}
	zero := s.boot + "-0"
	res, ids := open(zero, "")
	if h := res.Header; h.Get("Content-Type") != "text/event-stream" || h.Get("Cache-Control") != "no-store" || h.Get("X-Accel-Buffering") != "no" {
		t.Errorf("headers: %v", res.Header)
	}
	time.Sleep(500 * time.Millisecond)
	m.seq <- 1
	m.ch <- struct{}{}
	if id := next(ids); id != s.boot+"-1" {
		t.Errorf("after a change: %q (an up-to-date page should have got nothing before it)", id)
	}
	s.ShutDown()
	s.ShutDown() // twice is harmless
	if id, more := <-ids; more {
		t.Errorf("the stream should have ended, got %q", id)
	}
	// a page from before a restart is behind whatever its number says; what the browser saw last beats the page's own
	_, ids = open("0ld-1", "")
	if id := next(ids); id != s.boot+"-1" {
		t.Errorf("a page from another run: %q", id)
	}
	_, ids = open("0ld-1", s.boot+"-1")
	if id := next(ids); id != "" {
		t.Errorf("a browser that is up to date: %q", id)
	}
}

// UAT 2.4, 2.6 and 2.10: the Worktrees page, the changes a worktree made to a doc, and the feed's note.
func TestWorktreesDiffAndFeed(t *testing.T) {
	s := worktreeServer(t)
	body := get(t, s, "localhost:8686", "/worktrees").Body.String()
	contains(t, "Worktrees", body, `<span class="pname">feature-certs</span> <span class="pill s-live">active</span>`, "<code>feature/certs</code>",
		`href="/p/example/ledger?v=feature-certs">ledger - 1 doc</a>`, "certs - draft", "base", `sse-connect="/events?seen=`)
	contains(t, "by repo", body, "<h2>example</h2>", `<a href="/worktrees" aria-current="page">By repo</a>`)
	latest := get(t, s, "localhost:8686", "/worktrees?sort=latest").Body.String()
	contains(t, "latest first", latest, `<span class="pname">feature-certs</span>`, `<a href="/worktrees?sort=latest" aria-current="page">Latest first</a>`, "example · ")
	if strings.Contains(latest, "<h2>example</h2>") {
		t.Error("latest first is one list, with no heading for each repo")
	}
	contains(t, "Activity", get(t, s, "localhost:8686", "/activity").Body.String(), "starts empty each time")

	doc := "/p/example/ledger/doc/roadmap"
	contains(t, "the doc", get(t, s, "localhost:8686", doc+"?v=feature-certs").Body.String(), `href="`+doc+`?diff=1&amp;v=feature-certs"`)
	contains(t, "its changes", get(t, s, "localhost:8686", doc+"?diff=1&v=feature-certs").Body.String(), "<del>⬜</del><ins>✅ 2026-12-23</ins>")
	contains(t, "a new doc", get(t, s, "localhost:8686", "/p/example/certs/doc/readme?diff=1&v=feature-certs").Body.String(), "new in this worktree")
	if b := get(t, s, "localhost:8686", doc).Body.String(); strings.Contains(b, "diff=1") {
		t.Error("the main checkout's doc has no changes to offer")
	}
	contains(t, "the metrics", get(t, s, "localhost:8686", "/metrics").Body.String(), "overwatch_projects 3", "overwatch_checkouts 3", "overwatch_sse_clients 0", "overwatch_watch_events_total 0")
}
