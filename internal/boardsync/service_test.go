package boardsync

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

const (
	roadmap = `# Roadmap

## Phase 1 - Import
| ✓ | # | Step | UAT |
| - | - | ---- | --- |
| ✅ 2027-01-04 | 1.1 | **the accounts page**: each account with its cost | 1.1 |
| ⬜ | 1.2 | CSV import | - |
`
	uat = `# Tests

## 1 - Import
| ✓ | # | Criterion |
| - | - | --------- |
| ✅ 2027-01-05 | 1.1 | Every account shows its cost |
| ⬜ | 1.2 | A file imports |

## Cross-Cutting
| ✓ | # | Criterion |
| - | - | --------- |
| N/A | X.1 | Works offline |
`
	spec = "# Spec\n\n## Open Questions\n| # | Question | Answer |\n| - | - | - |\n| 1 | Which providers? | |\n"
)

func view(roadmap, spec, adr string) *board.View {
	v := &board.View{Checkout: board.MainCheckout, Branch: "main", Roadmap: docs.ParseRoadmap([]byte(roadmap), repoconfig.DefaultVocabulary),
		UAT: docs.ParseUAT([]byte(uat), repoconfig.DefaultVocabulary), Spec: docs.ParseSpec([]byte(spec), repoconfig.DefaultVocabulary, docs.Place{Rel: "docs/01-specification.md", Records: "docs/adr/*.md"})}
	v.Docs = []*board.Doc{{Key: "roadmap", Kind: "roadmap", Rel: "docs/03-roadmap.md"},
		{Key: "adr-0003", Kind: "adr", ADR: &docs.ADR{Number: 3, Title: "Keep amounts in cents", Status: adr}}}
	return v
}

// boards is a board the tests change by hand.
type boards struct {
	mu  sync.Mutex
	cur *board.Board
	ch  chan struct{}
}

func (b *boards) Current() *board.Board {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cur
}
func (b *boards) Subscribe() (<-chan struct{}, func()) { return b.ch, func() {} }
func (b *boards) set(main *board.View, worktrees ...*board.View) {
	b.mu.Lock()
	b.cur = &board.Board{Projects: []*board.Project{{ID: "home/ledger", Repo: "home", Name: "ledger", Main: main, Worktrees: worktrees}}}
	b.mu.Unlock()
	select {
	case b.ch <- struct{}{}:
	default:
	}
}

// target is the contract's receiver, which can also be made to misbehave.
type target struct {
	mu    sync.Mutex
	rc    *receiver
	calls []string
	bad   http.HandlerFunc
}

func (x *target) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	x.calls = append(x.calls, r.Method+" "+r.Header.Get("If-Match"))
	bad := x.bad
	x.mu.Unlock()
	if bad != nil {
		bad(w, r)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.rc.ServeHTTP(w, r)
}
func (x *target) misbehave(h http.HandlerFunc) { x.mu.Lock(); x.bad = h; x.mu.Unlock() }
func (x *target) count() int                   { x.mu.Lock(); defer x.mu.Unlock(); return len(x.calls) }

// card is a card as the receiver has it, and whether it is archived.
func (x *target) card(id string) (card, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	b := x.rc.boards["lookout:home/ledger"]
	if b == nil || b.cards[id] == nil {
		return card{}, false
	}
	return b.cards[id].card, b.cards[id].archived
}

type rig struct {
	*testing.T
	s      *Service
	boards *boards
	target *target
	log    *syncBuffer
	token  string // the file
	cfg    *repoconfig.Config
	stop   func()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

var quick = Timing{Settle: 30 * time.Millisecond, Check: time.Hour, Timeout: 150 * time.Millisecond, RetryMin: 40 * time.Millisecond, RetryMax: 80 * time.Millisecond}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{T: t, boards: &boards{ch: make(chan struct{}, 1)}, log: &syncBuffer{}, token: filepath.Join(t.TempDir(), "token"),
		target: &target{rc: &receiver{schema: compiled(t), boards: map[string]*synced{}}}}
	r.write(token)
	r.boards.set(view(roadmap, spec, "proposed"))
	srv := httptest.NewServer(r.target)
	t.Cleanup(srv.Close)
	r.cfg = &repoconfig.Config{Repos: []repoconfig.Repo{{Name: "home", DefaultBranch: "main"}}, Targets: []repoconfig.Target{{Name: "hub", URL: srv.URL + "/", TokenFile: r.token}}}
	r.start()
	t.Cleanup(func() { r.stop() })
	return r
}

func (r *rig) start() {
	r.s = New(Options{Config: r.cfg, Boards: r.boards, Self: "http://127.0.0.1:8686", Log: slog.New(slog.NewJSONHandler(r.log, nil)), Changed: func() {}, Timing: quick})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.s.Run(ctx); close(done) }()
	r.stop = func() { cancel(); <-done }
}

func (r *rig) write(token string) {
	r.Helper()
	if err := os.WriteFile(r.token, []byte(token+"\n"), 0o600); err != nil {
		r.Fatal(err)
	}
}

func (r *rig) status() Status { return r.s.Status("home", "ledger")[0] }

func (r *rig) until(what string, ok func() bool) {
	r.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	r.Fatalf("never: %s\nstatus %+v\nlog %s", what, r.status(), r.log)
}

func (r *rig) export() {
	r.Helper()
	r.until("the list", func() bool { return r.status().Known })
	r.s.Ask("hub", "home", "ledger", Export)
	r.until("exported", func() bool { return r.status().Bound })
}

// UAT 5.1: with no target there is no service, so nothing can be sent.
func TestNoTarget(t *testing.T) {
	if New(Options{Config: &repoconfig.Config{}}) != nil {
		t.Error("a service with no target")
	}
}

// UAT 5.2: what the docs become. The receiver has checked it against the schema.
func TestExport(t *testing.T) {
	r := newRig(t)
	r.export()
	r.target.mu.Lock()
	b := r.target.rc.boards["lookout:home/ledger"].last
	r.target.mu.Unlock()
	var got []string
	for _, l := range b.Lists {
		got = append(got, "# "+l.Title)
		for _, c := range l.Cards {
			got = append(got, fmt.Sprintf("%s | %s | %v %s", c.ID, c.Title, c.Done, c.DoneOn))
		}
	}
	want := []string{"# Decisions", "adr:0003 | 0003 - Keep amounts in cents | false ", "# Questions", "question:1 | Which providers? | false ",
		"# Phase 1 - Import", "step:1.1 | the accounts page | true 2027-01-04", "step:1.2 | CSV import | false ", "acceptance:1 | Phase 1 - acceptance | false ",
		"# Acceptance", "acceptance:X | Cross-Cutting - acceptance | true "}
	if b.Board.Title != "ledger" || !slices.Equal(got, want) {
		t.Errorf("board %q\n%s\nwant\n%s", b.Board.Title, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	c, _ := r.target.card("step:1.1")
	if c.Description != "the accounts page: each account with its cost\n\nCriteria: 1.1" || c.Links[0].URL != "http://127.0.0.1:8686/p/home/ledger#step-1.1" {
		t.Errorf("step 1.1: %+v", c)
	}
	if c, _ := r.target.card("acceptance:1"); len(c.Checklist) != 2 || !c.Checklist[0].Done || c.Checklist[1].Done || c.Checklist[0].ID != "uat:1.1" {
		t.Errorf("acceptance: %+v", c.Checklist)
	}
}

// UAT 5.4, 5.5, 5.6: a ticked step, an accepted decision, a closed question and a deleted step reach the board.
func TestFollows(t *testing.T) {
	r := newRig(t)
	r.export()
	r.boards.set(view(strings.Replace(roadmap, "| ⬜ | 1.2", "| ✅ 2027-01-06 | 1.2", 1), strings.Replace(spec, "Which providers? | |", "~~Which providers?~~ | closed: all |", 1), "accepted"))
	r.until("step 1.2 done", func() bool { c, _ := r.target.card("step:1.2"); return c.Done && c.DoneOn == "2027-01-06" })
	for _, id := range []string{"adr:0003", "question:1"} {
		if _, archived := r.target.card(id); !archived {
			t.Errorf("%s isn't archived", id)
		}
	}
	r.boards.set(view(roadmap[:strings.Index(roadmap, "| ⬜")], spec, "accepted"))
	r.until("step 1.2 archived", func() bool { _, archived := r.target.card("step:1.2"); return archived })
}

// UAT 5.15: a worktree's changes are never sent, nor is a main checkout that is on another branch.
func TestDefaultBranchOnly(t *testing.T) {
	r := newRig(t)
	r.export()
	n := r.target.count()
	ticked := view(strings.Replace(roadmap, "| ⬜ | 1.2", "| ✅ 2027-01-06 | 1.2", 1), spec, "proposed")
	ticked.Worktree, ticked.Checkout, ticked.Branch = true, "feature-x", "feature/x"
	r.boards.set(view(roadmap, spec, "proposed"), ticked)
	time.Sleep(5 * quick.Settle)
	other := *ticked
	other.Worktree, other.Checkout = false, board.MainCheckout
	r.boards.set(&other)
	r.until("why it stopped", func() bool { return strings.Contains(r.status().Problem, "is on feature/x, not main") })
	if got := r.target.count(); got != n {
		t.Errorf("%d requests after the export", got-n)
	}
	r.boards.set(view(strings.Replace(roadmap, "| ⬜ | 1.2", "| ✅ 2027-01-06 | 1.2", 1), spec, "proposed"))
	r.until("merged", func() bool { c, _ := r.target.card("step:1.2"); return c.Done && r.status().Problem == "" })
}

// UAT 5.9: after a restart the target says what is bound, and changes made meanwhile are sent.
func TestRestart(t *testing.T) {
	r := newRig(t)
	r.export()
	r.stop()
	r.boards.set(view(strings.Replace(roadmap, "| ⬜ | 1.2", "| ✅ 2027-01-06 | 1.2", 1), spec, "proposed"))
	r.start()
	r.until("bound again", func() bool { c, _ := r.target.card("step:1.2"); return r.status().Bound && c.Done })
}

// UAT 5.10 and N.15: failures show, are tried again less and less often, and the change gets there in the end.
func TestTargetFails(t *testing.T) {
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		says string
	}{
		"500": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, `{"detail":"the database is away"}`)
		}, "hub answered 500: the database is away"},
		"silence": {func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
		}, "hub didn't answer within 150ms"},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		}, "doesn't follow"},
		"not a hub":  {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }, "isn't board-sync"},
		"told off":   {func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Retry-After", "0"); w.WriteHeader(429) }, "asked Overwatch to wait"},
		"over limit": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(413) }, "hub answered 413"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.export()
			r.target.misbehave(tc.h)
			n := r.target.count()
			r.boards.set(view(strings.Replace(roadmap, "| ⬜ | 1.2", "| ✅ 2027-01-06 | 1.2", 1), spec, "proposed"))
			r.until("the failure", func() bool { return strings.Contains(r.status().Problem, tc.says) })
			if s := r.status(); !s.Bound || s.Retry.IsZero() {
				t.Errorf("status %+v", s)
			}
			r.until("a retry", func() bool { return r.target.count() >= n+3 })
			r.target.misbehave(nil)
			r.until("caught up", func() bool { c, _ := r.target.card("step:1.2"); return c.Done && r.status().Problem == "" })
		})
	}
}

func TestBackoff(t *testing.T) {
	w := &worker{o: Options{Timing: DefaultTiming}}
	var got []string
	for d, i := time.Duration(0), 0; i < 7; i++ {
		d = w.longer(d)
		got = append(got, d.String())
	}
	if s := strings.Join(got, " "); s != "30s 1m0s 2m0s 4m0s 8m0s 10m0s 10m0s" {
		t.Error(s)
	}
	if retryAfter("120") != 2*time.Minute || retryAfter("x") != 0 || retryAfter("-5") != 0 || retryAfter("99999999") != time.Hour {
		t.Error("Retry-After")
	}
}

// A target that is down from the start: overwatch says it can't tell, and finds out later.
func TestDownAtStart(t *testing.T) {
	r := newRig(t)
	r.stop()
	r.target.misbehave(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	r.start()
	r.until("the failure", func() bool {
		s := r.status()
		return !s.Known && strings.Contains(s.Problem, "503") && !s.Retry.IsZero()
	})
	r.target.misbehave(func(w http.ResponseWriter, _ *http.Request) { // hangs up
		c, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = c.Close()
		}
	})
	r.until("no answer", func() bool { return r.status().Problem == "Overwatch can't reach hub (EOF)" })
	r.target.misbehave(nil)
	r.s.Ask("hub", "home", "ledger", Sync)
	r.until("known", func() bool { s := r.status(); return s.Known && !s.Bound && s.Problem == "" && s.Note == "" })
}

// UAT 5.11, and a board deleted in the target: both stop the syncs, and neither brings the board back.
func TestStops(t *testing.T) {
	r := newRig(t)
	r.export()
	r.s.Ask("hub", "home", "ledger", Unbind)
	r.until("unbound", func() bool { s := r.status(); return !s.Bound && strings.HasPrefix(s.Note, "Unbound") })
	n := r.target.count()
	r.boards.set(view(strings.Replace(roadmap, "CSV import", "CSV", 1), spec, "proposed"))
	time.Sleep(5 * quick.Settle)
	if r.target.count() != n {
		t.Error("still syncing")
	}
	r.export()
	r.target.mu.Lock()
	delete(r.target.rc.boards, "lookout:home/ledger")
	r.target.mu.Unlock()
	r.boards.set(view(roadmap, spec, "proposed"))
	r.until("released", func() bool { s := r.status(); return !s.Bound && strings.Contains(s.Note, "deleted or unbound") })
	if _, ok := r.target.rc.boards["lookout:home/ledger"]; ok {
		t.Error("the board came back")
	}
}

// UAT 5.12: a revoked token says so and a new one works without a restart; neither is ever in the log or a message.
func TestToken(t *testing.T) {
	r := newRig(t)
	r.export()
	r.write("revoked-secret")
	r.target.misbehave(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(401)
		_, _ = fmt.Fprintf(w, `{"detail":"no such token: %s"}`, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	})
	r.s.Ask("hub", "home", "ledger", Sync)
	r.until("refused", func() bool {
		return strings.Contains(r.status().Problem, "hub refused the token - it may have been revoked")
	})
	if p := r.status().Problem; strings.Contains(p, "revoked-secret") {
		t.Error("the token is shown:", p)
	}
	r.write(token)
	r.target.misbehave(nil)
	r.until("working", func() bool { return r.status().Problem == "" })
	if err := os.Remove(r.token); err != nil {
		t.Fatal(err)
	}
	r.s.Ask("hub", "home", "ledger", Sync)
	r.until("no file", func() bool { return strings.Contains(r.status().Problem, "can't read the token file") })
	for _, never := range []string{token, "revoked-secret", "Which providers", "accounts page", r.token} {
		if strings.Contains(r.log.String(), never) {
			t.Errorf("the log has %q:\n%s", never, r.log)
		}
	}
}

// Text over the limits is shortened, two steps with one number get two ids, and a doc that can't be read stops the
// sync rather than archiving everything it made.
func TestMake(t *testing.T) {
	long := strings.Repeat("é", 12000)
	v := view("# R\n\n## Phase 1 - A\n| ✓ | # | Step |\n| - | - | - |\n| ⬜ | 1.1 | "+long+" |\n| ⬜ | 1.1 | again |\n", spec, "accepted")
	p := &board.Project{Repo: "home", Name: "ledger", Main: v}
	d, err := Make(p, "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := d.encode()
	if _, problem := (&receiver{schema: compiled(t)}).read(b); problem != "" {
		t.Error(problem)
	}
	cards := d.Lists[2].Cards
	if cards[0].ID != "step:1.1" || cards[1].ID != "step:1.1-again-2" || len([]rune(cards[0].Description)) != maxDescription || !strings.HasSuffix(cards[0].Title, "...") {
		t.Errorf("%s %s %d", cards[0].ID, cards[1].ID, len([]rune(cards[0].Description)))
	}
	v.Docs[0].Problem = "over 2 MB"
	if _, err := Make(p, ""); err == nil {
		t.Error("sent without the roadmap")
	}
	if _, err := Make(&board.Project{Worktrees: []*board.View{v}}, ""); err == nil {
		t.Error("sent a draft")
	}
	if _, ok := boardID("home", "my project"); ok {
		t.Error("an id with a space")
	}
}
