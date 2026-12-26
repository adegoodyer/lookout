package board

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

const (
	roadmap = "# Roadmap\n\n## Phase 1 - A\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ | 1.1 | first |\n| ⬜ | 1.2 | second |\n"
	uat     = "# UAT\n\n## 1 - A\n\n| ✓ | # | Criterion |\n| - | - | --------- |\n| ⬜ | 1.1 | it works |\n"
	spec    = "# Specification\n\n## Open Questions\n\n| # | Question | Answer |\n| - | - | - |\n| 1 | Which way? | |\n"
	adr     = "# 0001 - Go left\n\n- Status: proposed\n"
)

type repo struct {
	t    *testing.T
	root string
}

func (r repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "init.defaultBranch=master"}, args...)...)
	cmd.Dir = r.root
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r repo) write(rel, body string) {
	r.t.Helper()
	p := filepath.Join(r.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func newRepo(t *testing.T) (repo, *repoconfig.Config) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	r := repo{t, t.TempDir()}
	r.write(".gitignore", ".worktrees\n")
	r.write("apps/ledger/README.md", "# ledger\n\nStatus: **building**\n")
	r.write("apps/ledger/docs/01-specification.md", spec)
	r.write("apps/ledger/docs/02-user-acceptance-tests.md", uat)
	r.write("apps/ledger/docs/03-roadmap.md", roadmap)
	r.write("apps/ledger/docs/adr/0001-left.md", adr)
	r.git("init", "-q")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "base")
	r.git("worktree", "add", "-q", "-b", "feature/x", ".worktrees/feature-x")
	return r, &repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{{Name: "example", Path: r.root,
		DefaultBranch: "master", Worktrees: ".worktrees/*", Projects: "apps/*", Docs: repoconfig.DefaultDocs}}}
}

func start(t *testing.T, cfg *repoconfig.Config, poll time.Duration, set func(*Live)) *Live {
	t.Helper()
	l := NewLive(cfg, poll, slog.New(slog.DiscardHandler))
	if set != nil {
		set(l)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { l.Run(ctx); close(ended) }()
	t.Cleanup(func() { cancel(); <-ended })
	time.Sleep(300 * time.Millisecond) // the watches are on
	return l
}

// event waits for an event whose kind, checkout and text match, and says how long it took.
func event(t *testing.T, l *Live, kind, checkout, text string) (Event, time.Duration) {
	t.Helper()
	begin := time.Now()
	for time.Since(begin) < 8*time.Second {
		for _, e := range l.Events() {
			if e.Kind == kind && e.Checkout == checkout && strings.Contains(e.Text, text) {
				return e, time.Since(begin)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %s event in %s with %q; got %+v", kind, checkout, text, l.Events())
	return Event{}, 0
}

const wt = ".worktrees/feature-x/apps/ledger/docs/"

// UAT 2.2, and 2.1's half: a step, a criterion, a decision and a question each make an event saying what changed, in
// which worktree, with a link.
func TestEventsSayWhatChanged(t *testing.T) {
	t.Parallel()
	r, cfg := newRepo(t)
	l := start(t, cfg, 0, nil)
	r.write(wt+"02-user-acceptance-tests.md", strings.Replace(uat, "⬜", "✅ 2027-01-02", 1))
	e, took := event(t, l, "criterion-ticked", "feature-x", "criterion 1.1 ticked: it works")
	if e.Project != "ledger" || e.URL != "/p/example/ledger/doc/uat?v=feature-x" {
		t.Errorf("event: %+v", e)
	}
	t.Logf("ticked to event: %s", took)
	r.write(wt+"03-roadmap.md", strings.Replace(roadmap, "⬜ | 1.2", "✅ | 1.2", 1))
	event(t, l, "step-done", "feature-x", "step 1.2 done: second")
	r.write(wt+"adr/0001-left.md", strings.Replace(adr, "proposed", "accepted (2027-01-02)", 1))
	event(t, l, "adr-status", "feature-x", "decision 0001 accepted: Go left")
	r.write(wt+"01-specification.md", strings.Replace(spec, "Which way? | |", "~~Which way?~~ | closed: left |", 1))
	event(t, l, "question-closed", "feature-x", "question 1 closed: Which way?")
	r.write(wt+"03-roadmap.md", roadmap)
	r.write(wt+"adr/0002-new.md", "# 0002 - New\n\n- Status: proposed\n")
	event(t, l, "doc-changed", "feature-x", "0002 added")
}

// UAT 2.3: many saves of one doc make one event. N.7: a doc read half-written is read again once it is whole.
func TestManySavesOneEvent(t *testing.T) {
	t.Parallel()
	r, cfg := newRepo(t)
	l := start(t, cfg, 0, nil)
	for i := 0; i < 15; i++ {
		r.write(wt+"01-specification.md", spec+strings.Repeat("more\n", i+1))
		time.Sleep(100 * time.Millisecond)
	}
	r.write(wt+"03-roadmap.md", roadmap[:40]) // half a file
	time.Sleep(50 * time.Millisecond)
	r.write(wt+"03-roadmap.md", strings.Replace(roadmap, "⬜ | 1.1", "✅ | 1.1", 1))
	event(t, l, "step-done", "feature-x", "step 1.1 done")
	n := 0
	for _, e := range l.Events() {
		// not the roadmap's: a build may fall while it is half written, and its event is right to say it changed
		if e.Kind == "doc-changed" && strings.HasPrefix(e.Text, "Specification") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d events for the specification's 15 saves, want 1: %+v", n, l.Events())
	}
	v := l.Current().Project("example", "ledger").Version("feature-x")
	if v == nil || v.Summary.StepsDone != 1 || v.Summary.StepsTotal != 2 {
		t.Errorf("the whole roadmap should be read: %+v", v)
	}
}

// UAT 2.5, 2.7 and N.8: worktrees come and go with events however they are removed, and a merge moves a change from
// the worktree's version to the main one.
func TestWorktreesComeAndGo(t *testing.T) {
	t.Parallel()
	r, cfg := newRepo(t)
	l := start(t, cfg, 0, nil)
	r.write(wt+"03-roadmap.md", strings.Replace(roadmap, "⬜ | 1.1", "✅ | 1.1", 1))
	event(t, l, "step-done", "feature-x", "step 1.1 done")
	r.git("-C", ".worktrees/feature-x", "commit", "-q", "-am", "Tick 1.1")
	event(t, l, "commit", "feature-x", "Tick 1.1")
	r.git("merge", "-q", "--no-ff", "-m", "merge", "feature/x")
	event(t, l, "step-done", MainCheckout, "step 1.1 done")
	if p := l.Current().Project("example", "ledger"); len(p.Worktrees) != 0 || p.Main.Summary.StepsDone != 1 {
		t.Errorf("after the merge: %d worktree versions, main %+v", len(p.Worktrees), p.Main.Summary)
	}

	r.git("worktree", "add", "-q", "-b", "feature/y", ".worktrees/feature-y")
	event(t, l, "worktree-opened", "feature-y", "worktree opened on feature/y")
	r.write(".worktrees/feature-y/apps/certs/README.md", "# certs\n") // a folder made after the watches
	event(t, l, "project-added", "feature-y", "project added")
	r.git("worktree", "remove", ".worktrees/feature-x")
	event(t, l, "worktree-removed", "feature-x", "worktree removed")
	if err := os.RemoveAll(filepath.Join(r.root, ".worktrees/feature-y")); err != nil {
		t.Fatal(err)
	}
	event(t, l, "worktree-removed", "feature-y", "worktree removed")
}

// UAT 2.8 and N.12: with no file events - polling asked for, or the watches used up - changes still show, and overwatch
// says why it is slower.
func TestPolling(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*Live){
		"asked for": nil,
		"used up": func(l *Live) {
			l.add = func(*fsnotify.Watcher, string) error { return syscall.ENOSPC }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, cfg := newRepo(t)
			poll := pollGap
			if set != nil {
				poll = 0
			}
			l := start(t, cfg, poll, set)
			r.write(wt+"03-roadmap.md", strings.Replace(roadmap, "⬜ | 1.1", "✅ | 1.1", 1))
			if _, took := event(t, l, "step-done", "feature-x", "step 1.1 done"); took > 3*time.Second {
				t.Errorf("took %s", took)
			}
			if said := strings.Contains(l.Notice(), "max_user_watches"); said != (set != nil) {
				t.Errorf("notice: %q", l.Notice())
			}
		})
	}
}

// UAT N.11: 50 worktrees start in time and share out the watches.
func TestFiftyWorktrees(t *testing.T) {
	r, cfg := newRepo(t)
	for i := 0; i < 50; i++ {
		r.git("worktree", "add", "-q", "-b", fmt.Sprint("feature/n", i), fmt.Sprint(".worktrees/feature-n", i))
	}
	b := NewBuilder(cfg).Build()
	if b.Took > 15*time.Second || len(b.Checkouts) != 52 || len(b.Watch) > 400 {
		t.Errorf("%d checkouts in %s with %d watches", len(b.Checkouts), b.Took, len(b.Watch))
	}
	t.Logf("%d checkouts in %s, %d watches", len(b.Checkouts), b.Took.Round(time.Millisecond), len(b.Watch))
}

// Nothing changing makes no events and no new pages, and the feed keeps its newest 500.
func TestQuiet(t *testing.T) {
	t.Parallel()
	_, cfg := newRepo(t)
	l := start(t, cfg, 50*time.Millisecond, nil)
	time.Sleep(400 * time.Millisecond)
	if l.Seq() != 0 || len(l.Events()) != 0 {
		t.Errorf("seq %d, events %+v", l.Seq(), l.Events())
	}
	var id uint64
	var feed []Event
	for i := 0; i < MaxEvents+5; i++ {
		feed = addEvents(feed, []Event{{Kind: "commit"}}, &id, MaxEvents)
	}
	if len(feed) != MaxEvents || feed[0].ID != MaxEvents+5 {
		t.Errorf("%d events, newest %d", len(feed), feed[0].ID)
	}
}

// A link to another project's doc finds the right repo, though every repo has a README.md of its own.
func TestLinksStayInTheirRepo(t *testing.T) {
	t.Parallel()
	r, cfg := newRepo(t)
	r2, _ := newRepo(t)
	r2.write("README.md", "# two\n\nSee [the readme](README.md).\n")
	r.write("README.md", "# one\n\nSee [the readme](README.md).\n")
	a, b := cfg.Repos[0], cfg.Repos[0]
	a.Name, a.Projects, a.Worktrees = "one", ".", ""
	b.Name, b.Path, b.Projects, b.Worktrees = "two", r2.root, ".", ""
	cfg.Repos = []repoconfig.Repo{a, b}
	bd := Build(cfg)
	for _, n := range []string{"one", "two"} {
		if h := bd.Project(n, n).Main.Doc("readme").HTML; !strings.Contains(h, `href="/p/`+n+`/`+n+`/doc/readme"`) {
			t.Errorf("%s: %s", n, h)
		}
	}
}

// An index beside the decision records has its tab but isn't a decision.
func TestADRIndexIsNoDecision(t *testing.T) {
	t.Parallel()
	r, cfg := newRepo(t)
	r.write("apps/ledger/docs/adr/README.md", "# Decision records\n\n- [0001](0001-left.md)\n")
	v := Build(cfg).Project("example", "ledger").Main
	if len(v.ADRs) != 1 || v.Summary.ADROther != 0 || v.Doc("adr-README") == nil {
		t.Errorf("%d decisions, %+v", len(v.ADRs), v.Summary)
	}
}
