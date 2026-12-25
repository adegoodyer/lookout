package repoconfig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "overwatch.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// problemAt fails unless some problem is at line and contains want.
func problemAt(t *testing.T, ps Problems, line int, want string) {
	t.Helper()
	for _, p := range ps {
		if p.Line == line && strings.Contains(p.Msg, want) {
			return
		}
	}
	t.Errorf("no problem at line %d containing %q in:\n%s", line, want, ps.Error())
}

func TestGood(t *testing.T) {
	c, ps := Load("testdata/good.yaml")
	if ps != nil {
		t.Fatal(ps.Error())
	}
	if len(c.Repos) != 2 || c.Footer != "© 2026 You" || len(c.Targets) != 2 {
		t.Fatalf("%+v", c)
	}
	ex, led := c.Repos[0], c.Repos[1]
	if ex.DefaultBranch != "master" || ex.Worktrees != ".worktrees/*" || ex.Docs != DefaultDocs || ex.FileLink == "" {
		t.Errorf("example: %+v", ex)
	}
	// an extra project's layout starts from its repo's and changes only what it names
	if e := ex.ExtraProjects[0]; e.Name != "platform" || e.Docs.Roadmap != "roadmap.md" || e.Docs.Spec != DefaultDocs.Spec {
		t.Errorf("extra project: %+v", e)
	}
	// the defaults fill in what a repo leaves out
	if led.DefaultBranch != "main" || led.Projects != "." || led.Docs.ADRs != "docs/decisions/*.md" || led.Docs.Readme != "README.md" {
		t.Errorf("ledger: %+v", led)
	}
	if !slices.Equal(c.Vocabulary.Statuses, DefaultVocabulary.Statuses) || c.Vocabulary.Done != "✅" {
		t.Errorf("vocabulary: %+v", c.Vocabulary)
	}
	if !slices.Equal(c.Checks.Disable, []string{"step-date"}) || c.Checks.Severity["live-uat-ticked"] != "warning" {
		t.Errorf("checks: %+v", c.Checks)
	}
}

// UAT 1.1: a missing or invalid file is refused, naming the file, the line and the field.
func TestRefused(t *testing.T) {
	if _, ps := Load(filepath.Join(t.TempDir(), "nope.yaml")); len(ps) != 1 || !strings.Contains(ps[0].String(), "nope.yaml: no such file") {
		t.Errorf("missing: %v", ps)
	}

	_, ps := Load(write(t, "repos:\n  - name: a\n    path: /x\n  bad: [\n"))
	if len(ps) != 1 || ps[0].Line == 0 || !strings.Contains(ps[0].Msg, "not valid YAML") {
		t.Errorf("bad YAML: %v", ps)
	}

	_, ps = Load(write(t, `repos:
  - name: Example Repo
    path: relative/path
    colour: blue
    projects: 7
vocabulary:
  done: 7
sync:
  targets:
    - name: board
      url: https://board.example.com
`))
	problemAt(t, ps, 2, "repos.0.name")
	problemAt(t, ps, 3, "repos.0.path")
	problemAt(t, ps, 4, "colour")
	problemAt(t, ps, 5, "repos.0.projects")
	problemAt(t, ps, 7, "vocabulary.done")
	problemAt(t, ps, 10, "token_file")
	for _, p := range ps {
		if !strings.HasSuffix(p.File, "overwatch.yaml") {
			t.Errorf("a problem without its file: %v", p)
		}
	}

	if _, ps := Load(write(t, "")); len(ps) == 0 || !strings.Contains(ps.Error(), "repos") {
		t.Errorf("empty file: %v", ps)
	}
}

func TestRulesAfterTheSchema(t *testing.T) {
	_, ps := Load(write(t, `repos:
  - name: example
    path: /home/you/src/example
    worktrees: ../elsewhere/*
    extra_projects:
      - name: a
        dir: x
      - name: a
        dir: ../../etc
  - name: example
    path: /home/you/src/other
    projects: "[bad"
vocabulary:
  done: X
  todo: X
`))
	problemAt(t, ps, 4, "leaves the repo")
	problemAt(t, ps, 8, "two are called a")
	problemAt(t, ps, 9, "leaves the repo")
	problemAt(t, ps, 10, "two repos are called example (the first at line 2)")
	problemAt(t, ps, 12, "isn't a valid glob")
	problemAt(t, ps, 13, "same mark")
}

// UAT N.16: a sync target over plain http to another machine is refused; to this machine it is allowed.
func TestPlainHTTPOffMachine(t *testing.T) {
	_, ps := Load(write(t, `repos:
  - name: example
    path: /home/you/src/example
sync:
  targets:
    - name: lan
      url: http://board.example.com/board-sync
      token_file: /run/secrets/t
    - name: ip
      url: http://192.168.1.20:9000/board-sync
      token_file: /run/secrets/t
    - name: here
      url: http://localhost:9000/board-sync
      token_file: /run/secrets/t
`))
	problemAt(t, ps, 7, "plain http to board.example.com")
	problemAt(t, ps, 10, "plain http to 192.168.1.20")
	if len(ps) != 2 {
		t.Errorf("want 2 problems (localhost is fine):\n%s", ps.Error())
	}
}

func TestTooLarge(t *testing.T) {
	_, ps := Load(write(t, "footer: \""+strings.Repeat("x", maxFile)+"\"\n"))
	if len(ps) != 1 || !strings.Contains(ps[0].Msg, "larger than") {
		t.Errorf("%v", ps)
	}
}
