package http

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/version"
)

// worktreeServer serves two repos: one with a linked worktree that changes a roadmap and holds a project only it
// has, and a second repo that is one project. It needs the git binary to make the worktree.
func worktreeServer(t *testing.T) *Server {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "init.defaultBranch=master"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	root, other := t.TempDir(), t.TempDir()
	writeTo(t, filepath.Join(root, "apps/ledger/README.md"), "# ledger\n\nStatus: **building**\n")
	writeTo(t, filepath.Join(root, "apps/ledger/docs/03-roadmap.md"), "# Roadmap\n\n## Phase 1 - A\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ | 1.1 | a |\n")
	run(root, "init", "-q")
	run(root, "add", ".")
	run(root, "commit", "-q", "-m", "base")
	run(root, "worktree", "add", "-q", "-b", "feature/certs", ".worktrees/feature-certs")
	wt := filepath.Join(root, ".worktrees/feature-certs")
	writeTo(t, filepath.Join(wt, "apps/ledger/docs/03-roadmap.md"), "# Roadmap\n\n## Phase 1 - A\n| ✓ | # | Step |\n| - | - | ---- |\n| ✅ 2026-12-23 | 1.1 | a |\n")
	writeTo(t, filepath.Join(wt, "apps/certs/README.md"), "# certs\n\nStatus: **specification**\n")
	writeTo(t, filepath.Join(other, "README.md"), "# drills\n\nA log of restore drills.\n")
	run(other, "init", "-q")
	run(other, "add", ".")
	run(other, "commit", "-q", "-m", "base")

	cfg := &repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{
		{Name: "example", Path: root, DefaultBranch: "master", Worktrees: ".worktrees/*", Projects: "apps/*", Docs: repoconfig.DefaultDocs},
		{Name: "drills", Path: other, DefaultBranch: "master", Projects: ".", Docs: repoconfig.DefaultDocs},
	}}
	live := board.NewLive(cfg, 0, slog.New(slog.DiscardHandler))
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	s, err := New(Options{Version: version.Info{Release: "test", Commit: "test"}, Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed,
		Web: testWeb(t), Boards: live, Images: live, Statuses: repoconfig.DefaultVocabulary.Statuses})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// UAT 1.6: a project changed in a worktree says so, with a switcher to that version.
func TestWorktreeVersion(t *testing.T) {
	s := worktreeServer(t)
	body := get(t, s, "localhost:8686", "/projects").Body.String()
	contains(t, "the overview", body, `href="/p/example/ledger?v=feature-certs">changed in feature-certs</a>`)
	body = get(t, s, "localhost:8686", "/p/example/ledger?v=feature-certs").Body.String()
	contains(t, "the worktree version", body,
		`<a href="/p/example/ledger">main checkout</a>`,
		`aria-current="true">feature-certs <span class="n">1 doc changed</span>`,
		`Roadmap <span class="changed-mark">changed</span>`,
		"1 / 1 steps", // the worktree ticked it
		"<code>feature/certs</code>")
	body = get(t, s, "localhost:8686", "/p/example/ledger").Body.String()
	contains(t, "the main version", body, "0 / 1 steps")
}

// A link to a worktree's version outlives it: once the changes are merged or undone, or the worktree is removed, the
// main checkout's version shows with the reason, never a 404.
func TestWorktreeVersionGone(t *testing.T) {
	s := worktreeServer(t)
	root := s.opts.Boards.Current().Checkouts[0].Path
	wt := filepath.Join(root, ".worktrees/feature-certs")
	live := s.opts.Boards.(*board.Live)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { live.Run(ctx); close(ended) }()
	defer func() { cancel(); <-ended }()
	time.Sleep(300 * time.Millisecond)
	shows := func(url, want string) {
		t.Helper()
		var w *httptest.ResponseRecorder
		for i := 0; i < 100; i++ {
			if w = get(t, s, "localhost:8686", url); strings.Contains(w.Body.String(), want) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d without %q", url, w.Code, want)
		}
	}
	b, err := os.ReadFile(filepath.Join(root, "apps/ledger/docs/03-roadmap.md"))
	if err != nil {
		t.Fatal(err)
	}
	writeTo(t, filepath.Join(wt, "apps/ledger/docs/03-roadmap.md"), string(b)) // undone
	for _, u := range []string{"/p/example/ledger?v=feature-certs", "/p/example/ledger/doc/roadmap?v=feature-certs", "/p/example/ledger/doc/roadmap?diff=1&v=feature-certs"} {
		shows(u, "<b>feature-certs</b> has no changes to this project now")
	}
	for _, e := range live.Events() {
		if e.URL != "" {
			if c := get(t, s, "localhost:8686", e.URL).Code; c != 200 {
				t.Errorf("the feed links to %s: %d", e.URL, c)
			}
		}
	}
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	shows("/p/example/ledger?v=feature-certs", "There is no worktree <b>feature-certs</b> now")
	if c := get(t, s, "localhost:8686", "/p/example/certs?v=feature-certs").Code; c != 404 {
		t.Errorf("a draft that went with its worktree: %d", c)
	}
}

// UAT 1.7: a project only in a worktree is a draft, with its branch.
func TestDraftProject(t *testing.T) {
	s := worktreeServer(t)
	contains(t, "the overview", get(t, s, "localhost:8686", "/projects").Body.String(), `<span class="pill">draft in feature-certs</span>`)
	w := get(t, s, "localhost:8686", "/p/example/certs")
	if w.Code != 200 {
		t.Fatalf("draft page: %d", w.Code)
	}
	contains(t, "the draft page", w.Body.String(), "draft - only in a worktree", `<span class="pill s-specification">specification</span>`)
}

// UAT 1.8: a second repo shows beside the first and the overview filters by repo.
func TestSecondRepo(t *testing.T) {
	s := worktreeServer(t)
	body := get(t, s, "localhost:8686", "/projects").Body.String()
	contains(t, "the overview", body, `href="/p/drills/drills"`, `<span class="filter-label">Repo</span>`, `href="/projects?repo=drills"`)
	body = get(t, s, "localhost:8686", "/projects?repo=drills").Body.String()
	if strings.Contains(body, `class="pname" href="/p/example/ledger"`) || !strings.Contains(body, `href="/p/drills/drills"`) {
		t.Error("the repo filter didn't filter")
	}
}

// A project with no status, roadmap or acceptance tests is in a table of its own, and the strip says what matters now.
func TestOtherProjectsAndStrip(t *testing.T) {
	s := worktreeServer(t)
	body := get(t, s, "localhost:8686", "/projects").Body.String()
	contains(t, "the overview", body, `aria-label="At a glance"`, `class="latest"`)
	main, others, ok := strings.Cut(body, `id="others-h"`)
	if !ok || strings.Contains(main, `class="pname" href="/p/drills/drills"`) || !strings.Contains(others, `class="pname" href="/p/drills/drills"`) {
		t.Error("drills has only a README, so it belongs under Without a plan")
	}
	if strings.Contains(others, `class="pname" href="/p/example/ledger"`) || strings.Contains(others, `data-label="Steps"`) {
		t.Error("Without a plan has more than it should")
	}
}
