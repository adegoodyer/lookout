package selfcheck

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// a repo laid out its own way: the check says what it read and what it couldn't, where the board would only be blank
func TestProjectsRead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to make the fixture")
	}
	root := t.TempDir()
	write(t, filepath.Join(root, "README.md"), "# shop\n")
	write(t, filepath.Join(root, "ROADMAP.md"), "# Plan\n\n- [x] one\n- [ ] two\n")
	write(t, filepath.Join(root, "docs/02-user-acceptance-tests.md"), "# Tests\n\n| Check | OK |\n| - | - |\n| a | b |\n")
	write(t, filepath.Join(root, "docs/adr/0001-go.md"), "# Go\n")
	write(t, filepath.Join(root, "docs/adr/queues.md"), "# Queues\n")
	write(t, filepath.Join(root, "docs/adr/README.md"), "# Records\n")
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil { //nolint:gosec // a test's own folder
		t.Fatalf("%s", out)
	}
	c := cfg(repoconfig.Repo{Name: "shop", Path: root, DefaultBranch: "main", Projects: ".", Docs: repoconfig.DefaultDocs})
	c.Vocabulary = repoconfig.DefaultVocabulary
	r := Run(context.Background(), c, Options{})
	line(t, r, OK, "shop/shop: 1 decision record(s)")
	line(t, r, Warn, "no roadmap at docs/03-roadmap.md, but ROADMAP.md is there - set docs.roadmap")
	line(t, r, Warn, "docs/02-user-acceptance-tests.md:3: no criteria found: this table's columns are check, ok")
	line(t, r, Warn, "docs/adr/0001-go.md has no status")
	line(t, r, Warn, "docs/adr/queues.md isn't read as a decision record")
	c.Repos[0].Docs.Roadmap = "ROADMAP.md"
	line(t, Run(context.Background(), c, Options{}), OK, "1 of 2 steps done in 1 phase(s)")
}
