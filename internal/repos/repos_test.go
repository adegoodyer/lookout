package repos

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// fixture makes a repo the way the App Factory lays one out - a project with its docs on master - and a linked
// worktree under .worktrees that changes the roadmap and adds a project only it has. The tests need the git binary
// to make the worktree; overwatch itself reads it with go-git.
func fixture(t *testing.T) (root string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	root = t.TempDir()
	gitc := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "init.defaultBranch=master"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	files := map[string]string{
		"apps/ledger/README.md":                      "# ledger\n",
		"apps/ledger/docs/01-specification.md":       "# Specification\n",
		"apps/ledger/docs/03-roadmap.md":             "# Roadmap\n",
		"apps/ledger/docs/adr/0001-server.md":        "# 0001 - Server\n",
		"apps/ledger/docs/adr/0002-no-database.md":   "# 0002 - No database\n",
		"apps/_shared/README.md":                     "# shared, not a project\n",
		"platform/roadmap.md":                        "# Platform roadmap\n",
		"apps/ledger/.env":                           "SECRET=example\n",
		"apps/ledger/docs/adr/0003-tokens.ignore":    "not an adr\n",
		"apps/ledger/docs/adr/0004-session-token.md": "# 0004 - Session token - a doc about tokens, not a secret\n",
	}
	for rel, body := range files {
		writeFile(t, filepath.Join(root, rel), body)
	}
	gitc(root, "init", "-q")
	gitc(root, "add", ".")
	gitc(root, "commit", "-q", "-m", "base")
	gitc(root, "worktree", "add", "-q", "-b", "feature/pantry", ".worktrees/feature-pantry")
	wt := filepath.Join(root, ".worktrees", "feature-pantry")
	writeFile(t, filepath.Join(wt, "apps/ledger/docs/03-roadmap.md"), "# Roadmap\n\n| ✓ | # | Step |\n")
	writeFile(t, filepath.Join(wt, "apps/pantry/README.md"), "# pantry\n")
	writeFile(t, filepath.Join(wt, "apps/pantry/docs/01-specification.md"), "# Specification\n")
	// master moves on after the worktree was made: the worktree didn't change this doc, so it mustn't count as its
	writeFile(t, filepath.Join(root, "apps/ledger/docs/01-specification.md"), "# Specification\n\nChanged on master.\n")
	gitc(root, "commit", "-q", "-am", "master moves on")
	return root
}

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func config(root string) *repoconfig.Config {
	return &repoconfig.Config{Repos: []repoconfig.Repo{{
		Name: "example", Path: root, DefaultBranch: "master", Worktrees: ".worktrees/*", Projects: "apps/*",
		Docs:          repoconfig.DefaultDocs,
		ExtraProjects: []repoconfig.ExtraProject{{Name: "platform", Dir: "platform", Docs: repoconfig.Docs{Roadmap: "roadmap.md"}}},
	}}}
}

func project(t *testing.T, s *Snapshot, id string) *Project {
	t.Helper()
	for _, p := range s.Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no project %s in %v", id, s.Projects)
	return nil
}

func rels(docs []Doc) []string {
	var out []string
	for _, d := range docs {
		out = append(out, d.Kind+":"+d.Rel)
	}
	return out
}

func TestDiscover(t *testing.T) {
	root := fixture(t)
	s := Discover(config(root))

	if len(s.Checkouts) != 2 || s.Checkouts[0].Kind != Main || s.Checkouts[0].Branch != "master" {
		t.Fatalf("checkouts: %+v", s.Checkouts)
	}
	ids := []string{}
	for _, p := range s.Projects {
		ids = append(ids, p.ID)
	}
	// _shared and .worktrees are not projects; the extra project is
	if !slices.Equal(ids, []string{"example/ledger", "example/pantry", "example/platform"}) {
		t.Errorf("projects: %v", ids)
	}

	ledger := project(t, s, "example/ledger")
	want := []string{"readme:apps/ledger/README.md", "spec:apps/ledger/docs/01-specification.md", "roadmap:apps/ledger/docs/03-roadmap.md",
		"adr:apps/ledger/docs/adr/0001-server.md", "adr:apps/ledger/docs/adr/0002-no-database.md", "adr:apps/ledger/docs/adr/0004-session-token.md"}
	if ledger.Draft() || !slices.Equal(rels(ledger.Main.Docs), want) {
		t.Errorf("ledger docs: %v", rels(ledger.Main.Docs))
	}

	platform := project(t, s, "example/platform")
	if got := rels(platform.Main.Docs); !slices.Equal(got, []string{"roadmap:platform/roadmap.md"}) {
		t.Errorf("platform docs: %v", got)
	}
	if len(s.Warnings) != 0 {
		t.Errorf("warnings: %v", s.Warnings)
	}
}

// UAT 1.6: each worktree is found with its branch, and a project it changes says so.
func TestWorktreeChanges(t *testing.T) {
	s := Discover(config(fixture(t)))
	wt := s.Checkouts[1]
	if wt.Kind != Worktree || wt.Name != "feature-pantry" || wt.Branch != "feature/pantry" || len(wt.Head) != 8 || wt.HeadTime.IsZero() {
		t.Fatalf("worktree: %+v", wt)
	}
	ledger := project(t, s, "example/ledger")
	ch := ledger.Changed()
	if len(ch) != 1 || ch[0].Checkout.Name != "feature-pantry" || !slices.Equal(ch[0].Changed, []string{"apps/ledger/docs/03-roadmap.md"}) {
		t.Errorf("ledger changes: %+v", ch)
	}
	if len(project(t, s, "example/platform").Changed()) != 0 {
		t.Error("platform is unchanged in the worktree")
	}
}

// UAT 1.7: a project that exists only in a worktree is a draft, with its branch.
func TestDraft(t *testing.T) {
	s := Discover(config(fixture(t)))
	p := project(t, s, "example/pantry")
	if !p.Draft() || len(p.Versions) != 1 || p.Versions[0].Checkout.Branch != "feature/pantry" {
		t.Fatalf("pantry: %+v", p)
	}
	// every doc of a draft is new, so every one has changed
	if !slices.Equal(p.Versions[0].Changed, []string{"apps/pantry/README.md", "apps/pantry/docs/01-specification.md"}) {
		t.Errorf("draft changes: %v", p.Versions[0].Changed)
	}
}

func TestRemovedWorktreeAndBadRepo(t *testing.T) {
	root := fixture(t)
	// a worktree deleted with rm -rf rather than git worktree remove (UAT N.8 - the part discovery owns)
	if err := os.RemoveAll(filepath.Join(root, ".worktrees", "feature-pantry")); err != nil {
		t.Fatal(err)
	}
	cfg := config(root)
	cfg.Repos = append(cfg.Repos, repoconfig.Repo{Name: "missing", Path: filepath.Join(root, "nope"), DefaultBranch: "main", Projects: "apps/*", Docs: repoconfig.DefaultDocs})
	s := Discover(cfg)
	if len(s.Checkouts) != 1 || project(t, s, "example/ledger").Draft() {
		t.Errorf("after the worktree went: %+v", s.Checkouts)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "missing: can't read the repo") {
		t.Errorf("warnings: %v", s.Warnings)
	}
}

// UAT N.5: a doc pattern that matches a secret file reaches nothing, and says so.
func TestDocPatternCantReachSecrets(t *testing.T) {
	root := fixture(t)
	cfg := config(root)
	cfg.Repos[0].Docs.Readme = ".env"
	cfg.Repos[0].Docs.ADRs = "docs/adr/*"
	s := Discover(cfg)
	for _, d := range project(t, s, "example/ledger").Main.Docs {
		if strings.Contains(d.Rel, ".env") || strings.HasSuffix(d.Rel, ".ignore") {
			t.Errorf("a secret file became a doc: %s", d.Rel)
		}
	}
	joined := strings.Join(s.Warnings, "\n")
	if !strings.Contains(joined, "apps/ledger/.env isn't read - on the never-read list") || !strings.Contains(joined, "0003-tokens.ignore isn't read") {
		t.Errorf("warnings: %v", s.Warnings)
	}
}

// UAT N.4: paths that climb out, symlinks that point outside or at a secret, and .git are never read.
func TestReadFileRefuses(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(root, "docs/roadmap.md"), "ok")
	writeFile(t, filepath.Join(root, ".env"), "SECRET=example")
	writeFile(t, filepath.Join(outside, "id_ed25519"), "PRIVATE KEY")
	writeFile(t, filepath.Join(root, ".git/config"), "[core]")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Symlink(filepath.Join(outside, "id_ed25519"), filepath.Join(root, "docs/key.md")))
	must(os.Symlink("../.env", filepath.Join(root, "docs/env.md")))
	must(os.Symlink("roadmap.md", filepath.Join(root, "docs/alias.md")))

	if b, err := ReadFile(root, "docs/roadmap.md", nil); err != nil || string(b) != "ok" {
		t.Errorf("a plain doc: %q %v", b, err)
	}
	if b, err := ReadFile(root, "docs/alias.md", nil); err != nil || string(b) != "ok" {
		t.Errorf("a link inside the repo: %q %v", b, err)
	}
	for _, rel := range []string{"../../etc/passwd", "/etc/passwd", ".env", "docs/../.env", ".git/config", "docs/key.md", "docs/env.md", "app.pem", "tokens.yaml", "hub-token", "github_token"} {
		b, err := ReadFile(root, rel, nil)
		if !errors.Is(err, ErrRefused) || b != nil {
			t.Errorf("%s: %q %v", rel, b, err)
		}
		if err != nil && (strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "PRIVATE")) {
			t.Errorf("%s: the error shows the file's contents", rel)
		}
	}
	if _, err := ReadFile(root, "docs/roadmap.md", []string{"docs/*"}); !errors.Is(err, ErrRefused) {
		t.Errorf("an excluded doc: %v", err)
	}
}

// UAT N.10 (the reading part): a doc over MaxDoc is refused by its size, not read whole.
func TestTooLarge(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "big.md"), strings.Repeat("x", MaxDoc+10))
	if _, err := ReadFile(root, "big.md", nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("%v", err)
	}
}

// git maintenance's loose-objects task moves objects into loose-*.pack, which go-git alone doesn't read. Discovery
// must still find the merge base there, or every doc master changed would count as the worktree's.
func TestMaintenancePacks(t *testing.T) {
	root := fixture(t)
	for i := 0; i < 2; i++ { // the first run packs the loose objects, the second deletes the packed loose copies
		cmd := exec.Command("git", "maintenance", "run", "--task=loose-objects")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git maintenance isn't available: %v %s", err, out)
		}
	}
	if packs, _ := filepath.Glob(filepath.Join(root, ".git/objects/pack/loose-*.pack")); len(packs) == 0 {
		t.Skip("git maintenance made no loose-*.pack here")
	}
	// the failure this guards against: go-git on its own can't see the commits any more
	plain, err := git.PlainOpen(root)
	if err != nil {
		t.Fatal(err)
	}
	head, err := plain.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.CommitObject(head.Hash()); err == nil {
		t.Skip("this go-git reads loose-*.pack itself - the extra storage isn't needed")
	}

	s := Discover(config(root))
	if s.Checkouts[0].HeadTime.IsZero() {
		t.Error("the main checkout's head commit wasn't read")
	}
	ch := project(t, s, "example/ledger").Changed()
	if len(ch) != 1 || !slices.Equal(ch[0].Changed, []string{"apps/ledger/docs/03-roadmap.md"}) {
		t.Errorf("ledger changes with maintenance packs: %+v", ch)
	}
}

// The early-stopping merge base agrees with git's on every pair of commits in a history with merges both ways.
func TestMergeBaseMatchesGit(t *testing.T) {
	root := fixture(t)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, b := range []string{"one", "two"} {
		run("branch", b)
	}
	for i := 0; i < 4; i++ {
		for _, b := range []string{"one", "master", "two"} {
			run("checkout", "-q", b)
			run("commit", "-q", "--allow-empty", "-m", b)
		}
		run("merge", "-q", "-m", "m", "one") // one into two, then master into one
		run("checkout", "-q", "one")
		run("merge", "-q", "-m", "m", "master")
	}
	gr, closeRepo, err := openRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	all := strings.Fields(run("rev-list", "--all"))
	for i, a := range all {
		for _, b := range all[i:] {
			ca, _ := gr.CommitObject(plumbing.NewHash(a))
			cb, _ := gr.CommitObject(plumbing.NewHash(b))
			want := strings.Fields(run("merge-base", "--all", a, b))
			if got := mergeBase(ca, cb); got == nil || !slices.Contains(want, got.Hash.String()) {
				t.Fatalf("merge base of %s %s: %v, git says %v", a[:8], b[:8], got, want)
			}
		}
	}
}

// What a Finder remembers never hides a change: an edit, an edit of the same size and a new commit all show.
func TestFinderSeesChanges(t *testing.T) {
	root := fixture(t)
	f, cfg := NewFinder(), config(root)
	doc := filepath.Join(root, ".worktrees/feature-pantry/apps/ledger/docs/01-specification.md")
	base, _ := os.ReadFile(doc)
	changes := func() []string { return project(t, f.Discover(cfg), "example/ledger").Changed()[0].Changed }
	spec := "apps/ledger/docs/01-specification.md"
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(doc, old, old); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(changes(), spec) || len(f.files) == 0 {
		t.Fatal("the spec isn't changed yet, and should be remembered")
	}
	writeFile(t, doc, strings.Replace(string(base), "S", "Z", 1)) // the same size
	if !slices.Contains(changes(), spec) {
		t.Error("an edit of the same size was missed")
	}
	writeFile(t, doc, string(base))
	if slices.Contains(changes(), spec) {
		t.Error("putting it back still counts as changed")
	}
}
