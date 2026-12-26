package repoconfig

import "testing"

const repo = "repos:\n  - {name: a, path: /a}\n"

func TestStages(t *testing.T) {
	c, ps := Load(write(t, repo+"vocabulary:\n  statuses: [planned, active, building, archived]\n  stages: {live: active, retired: archived}\n"))
	if ps != nil {
		t.Fatal(ps)
	}
	for status, want := range map[string]string{"active": "live", "archived": "retired", "building": "building", "planned": "", "": ""} {
		if got := c.Vocabulary.Stage(status); got != want {
			t.Errorf("%q means %q, not %q", status, got, want)
		}
	}
	if c.Vocabulary.Stages.Specification != "" {
		t.Error("no status is called specification")
	}
	_, ps = Load(write(t, repo+"vocabulary:\n  stages:\n    live: shipped\n"))
	problemAt(t, ps, 5, `"shipped" isn't one of the statuses`)
}

func TestColumnsAreLowerCase(t *testing.T) {
	c, ps := Load(write(t, repo+"vocabulary:\n  columns: {step: ['Work  Item']}\n  headings: {questions: [Unresolved]}\n"))
	if ps != nil {
		t.Fatal(ps)
	}
	if c.Vocabulary.Columns.Step[0] != "work item" || c.Vocabulary.Headings.Questions[0] != "unresolved" {
		t.Errorf("%+v", c.Vocabulary)
	}
}

func TestLinkLabel(t *testing.T) {
	c := &Config{Repos: []Repo{{FileLink: "https://git.example.com/a/{path}", LinkLabel: "our Git"}, {FileLink: "https://gitlab.example.com/b/{path}"}}}
	for link, want := range map[string]string{
		"https://git.example.com/a/README.md":    "our Git",
		"https://gitlab.example.com/b/README.md": "GitLab",
		"https://github.com/x/y":                 "GitHub",
		"https://code.example.com/z":             "code.example.com",
	} {
		if got := c.LinkLabel(link); got != want {
			t.Errorf("%s: %q, not %q", link, got, want)
		}
	}
}
