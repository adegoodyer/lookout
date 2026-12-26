package repos

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// with no worktrees setting, git's own list says where they are, wherever that is
func TestWorktreesFromGit(t *testing.T) {
	root := fixture(t)
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // a test's own arguments
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	names := func(worktrees string) (out []string, s *Snapshot) {
		c := config(root)
		c.Repos[0].Worktrees = worktrees
		s = Discover(c)
		for _, co := range s.Checkouts {
			if co.Kind == Worktree {
				out = append(out, co.Name)
			}
		}
		return out, s
	}
	before, _ := names(".worktrees/*")
	outside := filepath.Join(t.TempDir(), "elsewhere")
	twin := filepath.Join(t.TempDir(), "elsewhere") // two folders of one name
	gone := filepath.Join(t.TempDir(), "gone")
	for i, d := range []string{outside, twin, gone} {
		git("worktree", "add", "-q", "-b", "side-"+string(rune('a'+i)), d)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	found, s := names("")
	if len(found) != len(before)+2 {
		t.Errorf("found %v; the glob finds %v", found, before)
	}
	seen := map[string]bool{}
	for _, n := range found {
		if seen[n] {
			t.Errorf("%s twice", n)
		}
		seen[n] = true
	}
	if !strings.Contains(strings.Join(s.Warnings, "\n"), "worktree gone isn't here") {
		t.Errorf("warnings: %v", s.Warnings)
	}
	if only, _ := names(".worktrees/*"); len(only) != len(before) {
		t.Errorf("a glob reads only its own: %v", only)
	}
	if none, _ := names(repoconfig.NoWorktrees); len(none) != 0 {
		t.Errorf("none: %v", none)
	}
}
