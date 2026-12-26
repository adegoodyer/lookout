package search

import (
	"fmt"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/docs"
)

func testBoard() *board.Board {
	step := func(id, text string, done bool) docs.Step {
		return docs.Step{ID: id, Anchor: "step-" + id, Text: text, Done: done}
	}
	main := &board.View{Checkout: board.MainCheckout,
		Roadmap: docs.Roadmap{Phases: []docs.Phase{{ID: "2", Steps: []docs.Step{step("2.1", "Import invoices from the provider", true), step("2.2", "A budget for each category", false)}}}},
		UAT:     docs.UAT{Phases: []docs.UATPhase{{ID: "2", Criteria: []docs.Criterion{{ID: "2.1", Anchor: "criterion-2.1", Text: "Importing the same invoice twice adds nothing"}}}}},
		Spec: docs.Spec{Questions: []docs.Question{{Line: 40, Number: "1", Anchor: "question-1", Text: "Which providers first?"},
			{Line: 41, Number: "2", Anchor: "question-2", Text: "Which currency?", Closed: true}}},
		Docs: []*board.Doc{{Key: "spec", Kind: "spec", Title: "Specification", Headings: []docs.Heading{{Level: 1, Text: "ledger", Anchor: "ledger", Line: 1}, {Level: 2, Text: "Open Questions", Anchor: "open-questions", Line: 38}}},
			{Key: "adr-0002", Kind: "adr", Title: "0002", ADR: &docs.ADR{Number: 2, Title: "Postgres rather than SQLite", Status: "accepted"},
				Headings: []docs.Heading{{Level: 1, Text: "0002 - Postgres rather than SQLite", Anchor: "x"}, {Level: 2, Text: "Considered", Anchor: "considered"}}}}}
	wt := *main
	wt.Checkout, wt.Worktree = "feature-budget", true
	wt.Roadmap = docs.Roadmap{Phases: []docs.Phase{{ID: "2", Steps: []docs.Step{step("2.1", "Import invoices from the provider", true), step("2.2", "A budget for each category", true)}}}}
	return &board.Board{Projects: []*board.Project{{Repo: "example", Name: "ledger", Main: main, Worktrees: []*board.View{&wt}}}}
}

func TestFind(t *testing.T) {
	x := New(testBoard())
	for _, c := range []struct{ query, kind, url string }{
		{"invoices", KindStep, "/p/example/ledger#step-2.1"},
		{"IMPORTING twice", KindCriterion, "/p/example/ledger#criterion-2.1"},
		{"sqlite", KindDecision, "/p/example/ledger/doc/adr-0002"},
		{"0002", KindDecision, "/p/example/ledger/doc/adr-0002"},
		{"providers", KindQuestion, "/p/example/ledger#question-1"},
		{"currency", KindQuestion, "/p/example/ledger/doc/spec#open-questions"},
		{"considered", KindHeading, "/p/example/ledger/doc/adr-0002#considered"},
		{"ledger", KindProject, "/p/example/ledger"},
		{"ledger budget", KindStep, "/p/example/ledger#step-2.2"},
	} {
		r := x.Find(c.query, "")
		if len(r.Groups) == 0 {
			t.Errorf("%q found nothing", c.query)
			continue
		}
		if g := r.Groups[0]; g.Kind != c.kind || g.Results[0].URL != c.url {
			t.Errorf("%q: %s %s, want %s %s", c.query, g.Kind, g.Results[0].URL, c.kind, c.url)
		}
	}
	for _, q := range []string{"", "   ", "nosuchword", "budget nosuchword"} {
		if r := x.Find(q, ""); r.Total != 0 || len(r.Groups) != 0 {
			t.Errorf("%q found %d", q, r.Total)
		}
	}
}

// Naming a project puts its own step first, before another project's that mentions it.
func TestProjectName(t *testing.T) {
	b := testBoard()
	other := &board.View{Checkout: board.MainCheckout, Roadmap: docs.Roadmap{Phases: []docs.Phase{{Steps: []docs.Step{{ID: "2.1", Text: "ledger sync"}}}}}}
	b.Projects = append([]*board.Project{{Repo: "example", Name: "alpha", Main: other}}, b.Projects...)
	if g := New(b).Find("ledger 2.1", "").Groups[0]; g.Project != "ledger" {
		t.Errorf("first is %s's", g.Project)
	}
}

// A worktree's version adds only what differs: the step it ticked, not the one it left alone.
func TestWorktree(t *testing.T) {
	x := New(testBoard())
	r := x.Find("budget category", "")
	if r.Total != 2 {
		t.Fatalf("%d results, want the main checkout's and the worktree's", r.Total)
	}
	got := r.Groups[0].Results[1]
	if got.Worktree != "feature-budget" || got.State != "done" || got.URL != "/p/example/ledger?v=feature-budget#step-2.2" {
		t.Errorf("%+v", got.Entry)
	}
	if r := x.Find("invoices provider", ""); r.Total != 1 {
		t.Errorf("an unchanged step came up %d times", r.Total)
	}
}

func TestExcerpt(t *testing.T) {
	long := strings.Repeat("padding words ", 40) + "the needle é here " + strings.Repeat("more words ", 40)
	p := parts(long, marker([]string{"needle"}))
	whole, hits := "", 0
	for _, x := range p {
		whole += x.Text
		if x.Hit {
			hits++
		}
	}
	if hits != 1 || len(whole) > excerpt+20 || !strings.HasPrefix(whole, "… ") || !strings.HasSuffix(whole, " …") {
		t.Errorf("%d hits in %q", hits, whole)
	}
}

func TestMostResults(t *testing.T) {
	v := &board.View{Checkout: board.MainCheckout}
	ph := docs.Phase{ID: "1"}
	for i := range 200 {
		ph.Steps = append(ph.Steps, docs.Step{ID: fmt.Sprintf("1.%d", i), Text: fmt.Sprintf("same words %d", i)})
	}
	v.Roadmap.Phases = []docs.Phase{ph}
	r := New(&board.Board{Projects: []*board.Project{{Repo: "r", Name: "p", Main: v}}}).Find("same", "")
	if r.Total != 200 || r.Shown != Most {
		t.Errorf("%d of %d", r.Shown, r.Total)
	}
}

// A search from a project's page puts that project first, unless the words name another.
func TestFindNearby(t *testing.T) {
	view := func(name string) *board.Project {
		v := &board.View{Docs: []*board.Doc{{Key: "adr-0001", Kind: "adr", ADR: &docs.ADR{Number: 1, Title: "Postgres for storage"}}}}
		return &board.Project{Repo: "r", Name: name, Main: v}
	}
	x := New(&board.Board{Projects: []*board.Project{view("ledger"), view("certs")}})
	for _, c := range []struct{ query, in, want string }{
		{"postgres", "", "ledger"},
		{"postgres", "/p/r/certs", "certs"},
		{"ledger postgres", "/p/r/certs", "ledger"},
	} {
		if g := x.Find(c.query, c.in).Groups[0]; g.Project != c.want {
			t.Errorf("%q from %q: %s first, want %s", c.query, c.in, g.Project, c.want)
		}
	}
}
