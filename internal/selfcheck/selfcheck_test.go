package selfcheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// fixture makes a repo with one project and a linked worktree; the tests need the git binary to make it.
func fixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "init.defaultBranch=master"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(t, filepath.Join(root, "apps/ledger/README.md"), "# ledger\n")
	write(t, filepath.Join(root, "apps/ledger/docs/03-roadmap.md"), "# Roadmap\n")
	write(t, filepath.Join(root, "apps/ledger/.env"), "SECRET=example\n")
	run("init", "-q")
	run("add", ".")
	run("commit", "-q", "-m", "base")
	run("worktree", "add", "-q", "-b", "feature/x", ".worktrees/feature-x")
	return root
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cfg(repos ...repoconfig.Repo) *repoconfig.Config { return &repoconfig.Config{Repos: repos} }

func repo(name, path string) repoconfig.Repo {
	return repoconfig.Repo{Name: name, Path: path, DefaultBranch: "master", Worktrees: ".worktrees/*", Projects: "apps/*", Docs: repoconfig.DefaultDocs}
}

func line(t *testing.T, r Report, level Level, want string) {
	t.Helper()
	for _, l := range r.Lines {
		if l.Level == level && strings.Contains(l.Text, want) {
			return
		}
	}
	t.Errorf("no %s line containing %q in %+v", level, want, r.Lines)
}

// UAT 1.2: each repo it can read, each it can't with why, and the watches for file events.
func TestRepos(t *testing.T) {
	root := fixture(t)
	r := Run(context.Background(), cfg(repo("example", root), repo("missing", filepath.Join(root, "nope"))), Options{})
	line(t, r, OK, "example: 2 checkout(s) (1 worktree(s)), 1 project(s)")
	line(t, r, Fail, "missing: can't be read")
	empty := filepath.Join(root, "apps/empty-submodule")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	sub := Run(context.Background(), cfg(repo("sub", empty)), Options{})
	line(t, sub, Fail, "sub: "+empty+" is an empty folder - a submodule that was never filled in?")
	line(t, r, Warn, "missing: can't read the repo at its path")
	line(t, r, OK, "file events: watching")
	if !r.Failed() {
		t.Error("an unreadable repo is a problem")
	}
}

// UAT N.9: a repo mounted at a different path - its worktree's .git names a path that isn't here - is named as such,
// and the main checkout still shows.
func TestMountedElsewhere(t *testing.T) {
	root := fixture(t)
	gitFile := filepath.Join(root, ".worktrees/feature-x/.git")
	write(t, gitFile, "gitdir: /home/someone-else/src/example/.git/worktrees/feature-x\n")
	r := Run(context.Background(), cfg(repo("example", root)), Options{})
	line(t, r, Warn, "worktree feature-x can't be read - the repo is mounted at a different path here than on your machine")
	line(t, r, OK, "example: 1 checkout(s) (0 worktree(s)), 1 project(s)")
}

// UAT N.5 (overwatch check's half): a doc pattern that reaches a secret file is skipped and said.
func TestSecretPatternWarned(t *testing.T) {
	root := fixture(t)
	c := repo("example", root)
	c.Docs.Readme = ".env"
	r := Run(context.Background(), cfg(c), Options{})
	line(t, r, Warn, "apps/ledger/.env isn't read - on the never-read list")
}

func TestEvents(t *testing.T) {
	root := fixture(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(root, "apps/ledger/docs/03-roadmap.md"), []byte("# Roadmap\n\nsaved\n"), 0o644)
	}()
	r := Run(context.Background(), cfg(repo("example", root)), Options{Events: 5 * time.Second})
	line(t, r, OK, "file events arrive: 03-roadmap.md changed")

	r = Run(context.Background(), cfg(repo("example", root)), Options{Events: 200 * time.Millisecond})
	line(t, r, Warn, "set OVERWATCH_POLL_INTERVAL=2s")
}

func TestTargets(t *testing.T) {
	root := fixture(t)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the check sent a token")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer receiver.Close()
	dir := t.TempDir()
	private, public := filepath.Join(dir, "private"), filepath.Join(dir, "public")
	if err := os.WriteFile(private, []byte("t0ken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(public, []byte("t0ken"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := cfg(repo("example", root))
	c.Targets = []repoconfig.Target{
		{Name: "board", URL: receiver.URL + "/board-sync", TokenFile: private},
		{Name: "open", URL: receiver.URL + "/board-sync", TokenFile: public},
		{Name: "gone", URL: "http://127.0.0.1:1/board-sync", TokenFile: private},
		{Name: "untokened", URL: receiver.URL, TokenFile: filepath.Join(dir, "missing")},
	}
	r := Run(context.Background(), c, Options{})
	line(t, r, OK, "sync target board: 127.0.0.1")
	line(t, r, Warn, "sync target open: anyone on this machine can read")
	line(t, r, Fail, "sync target gone: no answer")
	line(t, r, Fail, "sync target untokened: no token file")
	for _, l := range r.Lines {
		if strings.Contains(l.Text, "t0ken") {
			t.Errorf("a token reached the report: %s", l.Text)
		}
	}
}
