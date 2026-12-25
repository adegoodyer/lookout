package graph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

const head = "| ✓ | # | Step | UAT | Needs |\n| - | - | ---- | --- | ----- |\n"

// boardOf builds a board of projects, each with this roadmap.
func boardOf(t *testing.T, roadmaps map[string]string) *board.Board {
	t.Helper()
	root := t.TempDir()
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	write := func(rel, s string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, md := range roadmaps {
		write("apps/"+name+"/README.md", "# "+name+"\n\nStatus: **building**\n")
		write("apps/"+name+"/docs/03-roadmap.md", "# Roadmap\n\n"+md)
		write("apps/"+name+"/docs/02-user-acceptance-tests.md", "# UAT\n\n## Phase 1 - Start\n\n| ✓ | # | Criterion |\n| - | - | --------- |\n| ✅ | 1.1 | It starts |\n| ⬜ | 1.2 | It stops |\n")
	}
	return board.Build(&repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{{Name: "example", Path: root,
		DefaultBranch: "master", Projects: "apps/*", Docs: repoconfig.DefaultDocs}}})
}

func project(t *testing.T, b *board.Board, name string) Graph {
	t.Helper()
	p := b.Project("example", name)
	if p == nil {
		t.Fatalf("no project %s", name)
	}
	return Project(b, p, p.Default())
}

func (g Graph) byLabel(box, label string) Node {
	for _, n := range g.Nodes {
		if n.Label == label && strings.HasPrefix(n.Box, box) {
			return n
		}
	}
	return Node{}
}

func (g Graph) edge(from, to Node) *Edge {
	for i, e := range g.Edges {
		if e.From == from.ID && e.To == to.ID {
			return &g.Edges[i]
		}
	}
	return nil
}

// UAT 4.2, 4.3 and 4.4: needs, across projects too, the implied order, blocked steps and the criteria a step names.
func TestProjectGraph(t *testing.T) {
	b := boardOf(t, map[string]string{
		"one": "## Phase 1 - Start\n\n" + head + "| ✅ | 1.1 | First | 1.1 | |\n| ⬜ | 1.2 | Second | 1.1, 1.2 | 1.1 |\n| ⬜ | 1.3 | Third | | 1.2, 9.9 |\n\n" +
			"## Phase 2 - Next\n\n" + head + "| ⬜ | 2.1 | Fourth | | example/two#1.1 |\n",
		"two": "## Phase 1 - Start\n\n" + head + "| ⬜ | 1.1 | Elsewhere | | |\n| ⬜ | 1.2 | Unrelated | | |\n",
	})
	g := project(t, b, "one")
	n11, n12, n13, n21 := g.byLabel("example/one", "1.1"), g.byLabel("example/one", "1.2"), g.byLabel("example/one", "1.3"), g.byLabel("example/one", "2.1")
	for label, want := range map[string]struct{ got, state string }{
		"1.1": {n11.State, Done}, "1.2": {n12.State, Todo}, "1.3": {n13.State, Blocked}, "2.1": {n21.State, Blocked},
	} {
		if want.got != want.state {
			t.Errorf("%s is %q, want %q", label, want.got, want.state)
		}
	}
	if e := g.edge(n11, n12); e == nil || e.Kind != Needs {
		t.Errorf("1.1 to 1.2: %+v", e)
	}
	if e := g.edge(Node{ID: g.Boxes[0].ID}, Node{ID: g.Boxes[1].ID}); e == nil || e.Kind != Order {
		t.Errorf("phase 1 to phase 2: %+v", e)
	}
	if g.edge(n13, n21) != nil {
		t.Error("the last step of a phase is joined to the first of the next, as well as their phases")
	}
	if len(n13.Missing) != 1 || n13.Missing[0] != "9.9" {
		t.Errorf("missing %v", n13.Missing)
	}
	far := g.byLabel("project:example/two", "1.1")
	if e := g.edge(far, n21); far.ID == "" || e == nil || e.Kind != Needs {
		t.Errorf("the need in another project: %+v %+v", far, e)
	}
	if g.byLabel("project:example/two", "1.2").ID != "" {
		t.Error("a step nothing here needs is on the map")
	}
	if len(g.Criteria) != 2 || !g.Criteria[0].Done || g.Criteria[1].Done {
		t.Errorf("criteria %+v", g.Criteria)
	}

	// The other side shows who waits on it.
	if other := project(t, b, "two"); other.byLabel("project:example/one", "2.1").ID == "" {
		t.Error("two's map doesn't show the step that waits on it")
	}
}

// A roadmap without a Needs column still draws, in its own order (UAT 4.1).
func TestNoNeeds(t *testing.T) {
	g := project(t, boardOf(t, map[string]string{"one": "## Phase 1 - Start\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ✅ | 1.1 | A |\n| ⬜ | 1.2 | B |\n"}), "one")
	if len(g.Nodes) != 2 || len(g.Edges) != 1 || g.Edges[0].Kind != Order {
		t.Errorf("%+v", g)
	}
}

// Needs in a circle are marked, never followed for ever; a step that only leads into the circle isn't in it (UAT N.14).
func TestCycle(t *testing.T) {
	b := boardOf(t, map[string]string{"one": "## Phase 1 - Start\n\n" + head +
		"| ⬜ | 1.1 | A | | 1.2 |\n| ⬜ | 1.2 | B | | 1.1 |\n| ⬜ | 1.3 | C | | 1.2 |\n| ⬜ | 1.4 | D | | 1.4 |\n"})
	g := project(t, b, "one")
	for label, want := range map[string]bool{"1.1": true, "1.2": true, "1.3": false, "1.4": true} {
		if n := g.byLabel("example/one", label); n.Cycle != want || n.State != Blocked {
			t.Errorf("%s: cycle %v, state %s", label, n.Cycle, n.State)
		}
	}
	for _, e := range g.Edges {
		if e.Kind == Needs && e.Cycle == (e.To == g.byLabel("example/one", "1.3").ID) {
			t.Errorf("%+v", e)
		}
	}
	if p := Portfolio(b); len(p.Nodes) != 1 || !p.Nodes[0].Cycle {
		t.Errorf("portfolio %+v", p.Nodes)
	}
}

// The portfolio is phases, joined where their steps need each other.
func TestPortfolio(t *testing.T) {
	b := boardOf(t, map[string]string{
		"one": "## Phase 1 - Start\n\n" + head + "| ✅ | 1.1 | A | | |\n\n## Phase 2 - Next\n\n" + head + "| ⬜ | 2.1 | B | | example/two#1.1 |\n",
		"two": "## Phase 1 - Start\n\n" + head + "| ⬜ | 1.1 | C | | |\n",
	})
	g := Portfolio(b)
	p1, p2, other := g.byLabel("project:example/one", "1"), g.byLabel("project:example/one", "2"), g.byLabel("project:example/two", "1")
	if p1.State != Done || p2.State != Blocked || other.State != Current || p1.Count != "1 / 1" {
		t.Errorf("states %q %q %q, count %q", p1.State, p2.State, other.State, p1.Count)
	}
	if e := g.edge(p1, p2); e == nil || e.Kind != Order {
		t.Errorf("order %+v", e)
	}
	if e := g.edge(other, p2); e == nil || e.Kind != Needs {
		t.Errorf("needs %+v", e)
	}
}

// A long chain is no deeper a problem than a short one, and an empty map is lists rather than nulls.
func TestLongChainAndEmpty(t *testing.T) {
	var md strings.Builder
	md.WriteString("## Phase 1 - Start\n\n" + head)
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&md, "| ⬜ | 1.%d | S | | 1.%d |\n", i, i%2000+1)
	}
	b := boardOf(t, map[string]string{"one": md.String()})
	start := time.Now()
	g := project(t, b, "one")
	if took := time.Since(start); took > 2*time.Second || len(g.Nodes) != 2000 || !g.Nodes[999].Cycle {
		t.Errorf("%d nodes in %s", len(g.Nodes), took)
	}
	out, err := json.Marshal(Portfolio(&board.Board{}))
	if err != nil || strings.Contains(string(out), "null") {
		t.Errorf("%s %v", out, err)
	}
}
