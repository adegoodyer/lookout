package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

func repo(t *testing.T, name, remote string, files ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	dir := filepath.Join(t.TempDir(), name)
	for _, f := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "trunk", dir}, {"-C", dir, "remote", "add", "origin", remote}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil { //nolint:gosec // a test's own arguments
			t.Fatalf("%v: %s", args, out)
		}
	}
	return dir
}

func load(t *testing.T, dirs ...string) (*repoconfig.Config, string, []string) {
	t.Helper()
	b, notes, err := Write(dirs)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "overwatch.yaml")
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c, ps := repoconfig.Load(f)
	if ps != nil {
		t.Fatalf("what init wrote doesn't load: %v\n%s", ps, b)
	}
	return c, string(b), notes
}

func TestOneProject(t *testing.T) {
	c, text, _ := load(t, repo(t, "My Shop", "https://me:s3cret@github.com/me/shop.git", "README.md", "ROADMAP.md", "docs/decisions/0001-x.md", "docs/03-notes.md"))
	r := c.Repos[0]
	if r.Name != "my-shop" || r.Projects != "." || r.Docs.Roadmap != "ROADMAP.md" || r.Docs.ADRs != "docs/decisions/*.md" || r.DefaultBranch != "trunk" {
		t.Errorf("%+v", r)
	}
	if r.FileLink != "https://github.com/me/shop/blob/trunk/{path}#L{line}" || strings.Contains(text, "s3cret") {
		t.Errorf("link: %s", r.FileLink)
	}
}

func TestSeveralProjects(t *testing.T) {
	dir := repo(t, "mono", "git@gitlab.com:team/mono.git", "docs/roadmap.md", "services/a/docs/plan.md", "services/b/docs/plan.md", "services/c/TODO.md", "packages/x/README.md")
	c, _, notes := load(t, dir, dir)
	r := c.Repos[0]
	if r.Projects != "services/*" || r.Docs.Roadmap != "docs/plan.md" || !strings.HasPrefix(r.FileLink, "https://gitlab.com/team/mono/-/blob/trunk/") {
		t.Errorf("%+v", r)
	}
	if len(r.ExtraProjects) != 1 || r.ExtraProjects[0].Dir != "." || r.ExtraProjects[0].Docs.Roadmap != "docs/roadmap.md" {
		t.Errorf("the repo's own plan: %+v", r.ExtraProjects)
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "c keeps its roadmap at TODO.md") {
		t.Errorf("notes: %v", notes)
	}
	if c.Repos[1].Name != "mono-2" {
		t.Errorf("two repos of one name: %s", c.Repos[1].Name)
	}
}

func TestNotARepo(t *testing.T) {
	for _, dir := range []string{t.TempDir(), "/no/such/folder"} {
		if _, _, err := Write([]string{dir}); err == nil {
			t.Errorf("%s: no error", dir)
		}
	}
}
