package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/overwatch/internal/checks"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

func exampleRepo(t *testing.T) (string, *repoconfig.Config) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/repo")); err != nil {
		t.Fatal(err)
	}
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	return root, &repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{{Name: "example", Path: root, DefaultBranch: "master", Projects: "apps/*", Docs: repoconfig.DefaultDocs}}}
}

func findings(cfg *repoconfig.Config, project string) map[string][]checks.Finding {
	out := map[string][]checks.Finding{}
	for _, f := range Build(cfg).Project("example", project).Main.Findings {
		out[f.Rule] = append(out[f.Rule], f)
	}
	return out
}

// Every rule finds its case in the example repo's rollouts, at the right line, and ledger, whose docs are in order but
// for one undecided decision and one open question, sets off nothing else (UAT 3.5).
func TestEveryRuleFindsItsCase(t *testing.T) {
	_, cfg := exampleRepo(t)
	got := findings(cfg, "rollouts")
	for rule, want := range map[string]struct {
		line int
		text string
	}{
		"unreadable":            {11, "a row outside its table"},
		"docs-for-status":       {0, "no runbook (docs/05-runbook.md)"},
		"adr-in-decisions":      {7, "links decision 0004"},
		"adr-status":            {3, "decision 0002 is still proposed"},
		"duplicate-ids":         {10, "step 1.2 is on line 9 as well as line 10"},
		"uat-refs":              {9, "criterion 1.9"},
		"needs-refs":            {10, "needs 1.7"},
		"internal-links":        {7, "adr/0004-cluster-adapters.md points at nothing"},
		"design-gate-questions": {12, "question 1"},
		"live-uat-ticked":       {3, "Tracking has 1 of 3"},
		"step-date":             {9, "step 1.2"},
	} {
		if f := got[rule]; len(f) == 0 || f[0].Line != want.line || !strings.Contains(f[0].Text, want.text) {
			t.Errorf("%s: %+v, want line %d %q", rule, f, want.line, want.text)
		}
	}
	for _, r := range checks.Rules {
		if r.Name != "status-behind" && len(got[r.Name]) == 0 { // rollouts is live, so its status can't be behind - checks has that test
			t.Errorf("%s has no case in the example repo", r.Name)
		}
	}
	if n := len(got["adr-in-decisions"]); n != 2 {
		t.Errorf("%d adr-in-decisions findings, want the missing record and the one not linked", n)
	}
	for rule := range findings(cfg, "ledger") {
		if rule != "adr-status" && rule != "design-gate-questions" {
			t.Errorf("ledger set off %s", rule)
		}
	}
}

func TestDisableAndSeverity(t *testing.T) {
	_, cfg := exampleRepo(t)
	cfg.Checks = repoconfig.Checks{Disable: []string{"step-date"}, Severity: map[string]string{"uat-refs": "info"}}
	got := findings(cfg, "rollouts")
	if len(got["step-date"]) != 0 {
		t.Error("a disabled rule reported")
	}
	if f := got["uat-refs"]; len(f) != 1 || f[0].Severity != checks.Info {
		t.Errorf("%+v", f)
	}
}

// A link's target can be a folder, a heading elsewhere or an anchor in HTML. A missing file in an empty folder isn't
// reported: that is a submodule nobody filled in.
func TestLinks(t *testing.T) {
	root, cfg := exampleRepo(t)
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "apps/certs/src"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("guide.md", "# Guide\n\n## Set-up & café `x_y`\n\n<a id=\"here\"></a>\n")
	write("apps/certs/README.md", "# certs\n\nStatus: **live**\n\n[ok](../../guide.md#set-up--café-x_y) [ok](../../guide.md#here) [ok](/guide.md) [ok](docs) [ok](#certs)\n"+
		"[ok](src/main.go) [ok](https://example.com/x) `[no](nowhere.md)`\n\n[bad](nowhere.md)\n\n[bad](../../guide.md#nope)\n\n[bad](../../../out.md)\n")
	var got []string
	for _, f := range findings(cfg, "certs")["internal-links"] {
		got = append(got, f.Text)
	}
	want := []string{"nowhere.md points at nothing", "../../guide.md#nope names a heading that isn't there", "../../../out.md points outside the repo"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q", got)
	}
}
