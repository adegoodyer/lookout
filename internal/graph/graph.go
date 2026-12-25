// Package graph works out the dependency map from the parsed roadmaps: what needs what, the order the docs imply, which
// steps are blocked and which wait on each other in a circle. The page only lays it out and draws it.
package graph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/adegoodyer/lookout/internal/board"
	"github.com/adegoodyer/lookout/internal/docs"
)

// The states a node can be in, as the map writes them on it.
const (
	Done    = "done"
	Todo    = "to do"
	Current = "current" // a phase only
	Blocked = "blocked"
	Aside   = "set aside"
)

// The kinds of edge. Each points from what comes first to what follows it.
const (
	Needs     = "needs"     // from the Needs column
	Order     = "order"     // implied: a step after the one above it, unless it says what it needs, and a phase after the last
	Criterion = "criterion" // a step names the criterion in its UAT column
)

// Graph is what a map shows: steps in their phases for one project, phases in their projects for the portfolio.
type Graph struct {
	Boxes    []Box  `json:"boxes"`
	Nodes    []Node `json:"nodes"`
	Criteria []Crit `json:"criteria"`
	Edges    []Edge `json:"edges"`
}

// Box groups nodes: a phase, another project's steps, or on the portfolio a project.
type Box struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Project string `json:"project"` // the project's name
	Group   string `json:"group"`   // boxes of one group follow each other: the project's
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Current bool   `json:"current,omitempty"`
	Other   bool   `json:"other,omitempty"` // another project's
}

// Node is a step, or on the portfolio a phase.
type Node struct {
	ID      string   `json:"id"`
	Box     string   `json:"box"`
	Label   string   `json:"label"` // its number, or "" when the doc gives none
	Title   string   `json:"title"` // short enough for the map
	Text    string   `json:"text"`
	State   string   `json:"state"`
	Cycle   bool     `json:"cycle,omitempty"` // it waits on itself, through the steps it needs
	Yours   bool     `json:"yours,omitempty"`
	Finish  bool     `json:"finished,omitempty"`
	Count   string   `json:"count,omitempty"` // a phase's steps done: "3 / 5"
	URL     string   `json:"url"`
	Doc     string   `json:"doc"`               // the roadmap it is in
	Source  string   `json:"source,omitempty"`  // its line on GitHub
	Missing []string `json:"missing,omitempty"` // needs that name no step
	Notes   []string `json:"notes,omitempty"`   // needs that are words, not a step's number
}

// Crit is an acceptance criterion that a step names.
type Crit struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
	URL   string `json:"url"`
}

// Edge joins two nodes, or a criterion and a step.
type Edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Cycle bool   `json:"cycle,omitempty"`
}

// step is one step anywhere on the board, with where it is and what it needs.
type step struct {
	docs.Step
	key     string
	p       *board.Project
	v       *board.View
	phase   int
	needs   []*step
	missing []string
	cycle   int // the circle it is in, or 0
}

func (s *step) state() string {
	switch {
	case s.Done:
		return Done
	case s.Skipped:
		return Aside
	}
	for _, n := range s.needs {
		if n.Open() {
			return Blocked
		}
	}
	return Todo
}

// index is every project's steps, each project in one version, with their needs found.
type index struct {
	steps   map[string][]*step // by project id, in the doc's order
	byID    map[string]*step   // <repo>/<project>#<step id>
	ordered []*step
}

// read indexes the board. One project can be shown in another version than its default: the map's own, in a worktree.
func read(b *board.Board, p *board.Project, v *board.View) *index {
	x := &index{steps: map[string][]*step{}, byID: map[string]*step{}}
	for _, pr := range b.Projects {
		view := pr.Default()
		if p != nil && pr.ID == p.ID {
			view = v
		}
		if view == nil {
			continue
		}
		for i, ph := range view.Roadmap.Phases {
			for _, st := range ph.Steps {
				s := &step{Step: st, key: pr.ID + "#" + st.Anchor, p: pr, v: view, phase: i}
				x.steps[pr.ID] = append(x.steps[pr.ID], s)
				x.ordered = append(x.ordered, s)
				if at := pr.ID + "#" + st.ID; x.byID[at] == nil { // a repeated number means its first step
					x.byID[at] = s
				}
			}
		}
	}
	for _, s := range x.ordered {
		for _, ref := range s.Needs {
			at := ref
			if !strings.Contains(ref, "#") {
				at = s.p.ID + "#" + ref
			}
			if n := x.byID[at]; n != nil {
				s.needs = append(s.needs, n)
			} else {
				s.missing = append(s.missing, ref)
			}
		}
	}
	x.cycles()
	return x
}

// cycles marks the steps that need each other in a circle: Tarjan's strongly connected components, with a stack of its
// own rather than recursion, so no roadmap is too deep for it.
func (x *index) cycles() {
	type visit struct {
		s    *step
		next int
	}
	order, low := map[*step]int{}, map[*step]int{}
	on := map[*step]bool{}
	var open []*step
	found := 0
	for _, root := range x.ordered {
		if order[root] != 0 {
			continue
		}
		enter := func(s *step) visit {
			order[s] = len(order) + 1
			low[s] = order[s]
			open = append(open, s)
			on[s] = true
			return visit{s: s}
		}
		work := []visit{enter(root)}
		for len(work) > 0 {
			at := &work[len(work)-1]
			if at.next < len(at.s.needs) {
				n := at.s.needs[at.next]
				at.next++
				if order[n] == 0 {
					work = append(work, enter(n))
				} else if on[n] {
					low[at.s] = min(low[at.s], order[n])
				}
				continue
			}
			s := at.s
			work = work[:len(work)-1]
			if len(work) > 0 {
				up := work[len(work)-1].s
				low[up] = min(low[up], low[s])
			}
			if low[s] != order[s] {
				continue
			}
			i := len(open) - 1
			for open[i] != s {
				i--
			}
			circle := len(open)-i > 1
			for _, n := range s.needs {
				circle = circle || n == s
			}
			if circle {
				found++
			}
			for _, m := range open[i:] {
				on[m] = false
				if circle {
					m.cycle = found
				}
			}
			open = open[:i]
		}
	}
}

// Project is one project's map in one version. Steps of other projects that it needs, or that need it, are there too,
// each in a box for its project.
func Project(b *board.Board, p *board.Project, v *board.View) Graph {
	x := read(b, p, v)
	g := empty()
	mine := x.steps[p.ID]
	for i, ph := range v.Roadmap.Phases {
		box := Box{ID: boxID(p, i), Label: phaseLabel(ph), Project: p.Name, Group: p.ID, Current: i == current(v)}
		box.Done, box.Total = progress(ph)
		g.Boxes = append(g.Boxes, box)
	}
	for _, s := range mine {
		g.Nodes = append(g.Nodes, s.node(boxID(p, s.phase)))
	}

	others := map[*step]bool{}
	other := func(s *step) {
		if s.p.ID == p.ID || others[s] {
			return
		}
		others[s] = true
		id := "project:" + s.p.ID
		n := s.node(id)
		at := -1
		for i := range g.Boxes {
			if g.Boxes[i].ID == id {
				at = i
			}
		}
		if at < 0 {
			g.Boxes = append(g.Boxes, Box{ID: id, Label: s.p.Name, Project: s.p.Name, Group: id, Other: true})
			at = len(g.Boxes) - 1
		}
		g.Boxes[at].Total++
		if n.Finish {
			g.Boxes[at].Done++
		}
		g.Nodes = append(g.Nodes, n)
	}
	for _, s := range x.ordered {
		for _, n := range s.needs {
			if s.p.ID == p.ID {
				other(n)
			} else if n.p.ID == p.ID {
				other(s)
			}
		}
	}

	joined := map[[2]string]bool{}
	for _, s := range x.ordered {
		for _, n := range s.needs {
			if (s.p.ID == p.ID || others[s]) && (n.p.ID == p.ID || others[n]) && !joined[[2]string{n.key, s.key}] {
				joined[[2]string{n.key, s.key}] = true
				g.Edges = append(g.Edges, Edge{From: n.key, To: s.key, Kind: Needs, Cycle: s.cycle != 0 && s.cycle == n.cycle})
			}
		}
	}
	for i := 1; i < len(mine); i++ {
		// a step that says what it needs has said what it follows
		if mine[i].phase == mine[i-1].phase && len(mine[i].needs) == 0 && !joined[[2]string{mine[i].key, mine[i-1].key}] {
			g.Edges = append(g.Edges, Edge{From: mine[i-1].key, To: mine[i].key, Kind: Order})
		}
	}
	for i := 1; i < len(v.Roadmap.Phases); i++ {
		g.Edges = append(g.Edges, Edge{From: boxID(p, i-1), To: boxID(p, i), Kind: Order})
	}
	g.criteria(p, v, mine)
	return g
}

// criteria adds the acceptance criteria that steps name, each once, joined to every step that names it.
func (g *Graph) criteria(p *board.Project, v *board.View, steps []*step) {
	byID := map[string]docs.Criterion{}
	for _, ph := range v.UAT.Phases {
		for _, c := range ph.Criteria {
			if _, twice := byID[c.ID]; !twice {
				byID[c.ID] = c
			}
		}
	}
	added := map[string]bool{}
	for _, s := range steps {
		named := map[string]bool{}
		for _, id := range s.Criteria {
			c, ok := byID[id]
			if !ok || named[id] {
				continue
			}
			named[id] = true
			key := p.ID + "#" + c.Anchor
			if !added[key] {
				added[key] = true
				g.Criteria = append(g.Criteria, Crit{ID: key, Label: c.ID, Text: c.Text, Done: c.Ticked || c.NA, URL: board.PageURL(p, v, "") + "#" + c.Anchor})
			}
			g.Edges = append(g.Edges, Edge{From: key, To: s.key, Kind: Criterion})
		}
	}
}

// Portfolio is every project's phases, with the needs of their steps drawn between phases.
func Portfolio(b *board.Board) Graph {
	x := read(b, nil, nil)
	g := empty()
	joined := map[[2]string]bool{}
	projects := slices.Clone(b.Projects)
	slices.SortStableFunc(projects, func(a, z *board.Project) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(z.Name))
	})
	for _, p := range projects {
		steps := x.steps[p.ID]
		if len(steps) == 0 {
			continue
		}
		v := steps[0].v
		now := current(v)
		box := Box{ID: "project:" + p.ID, Label: p.Name, Project: p.Name, Group: p.ID}
		for i, ph := range v.Roadmap.Phases {
			done, total := progress(ph)
			box.Done += done
			box.Total += total
			n := Node{ID: boxID(p, i), Box: box.ID, Label: PhaseID(ph.ID), Title: ph.Title, Text: ph.Title, State: Todo, Finish: done == total,
				Count: strconv.Itoa(done) + " / " + strconv.Itoa(total), URL: MapURL(p, v), Doc: board.PageURL(p, v, "roadmap"), Source: v.Link("roadmap", ph.Line)}
			if n.Finish {
				n.State = Done
			} else if i == now {
				n.State = Current
			}
			g.Nodes = append(g.Nodes, n)
		}
		g.Boxes = append(g.Boxes, box)
	}
	at := map[string]int{}
	for i, n := range g.Nodes {
		at[n.ID] = i
	}
	next := map[string]bool{} // phases whose next step has been seen
	for _, s := range x.ordered {
		to := boxID(s.p, s.phase)
		n := &g.Nodes[at[to]]
		n.Cycle = n.Cycle || s.cycle != 0
		if s.Open() && !next[to] {
			next[to] = true
			n.Yours = s.Yours
			if s.state() == Blocked {
				n.State = Blocked
			}
		}
		for _, need := range s.needs {
			from := boxID(need.p, need.phase)
			if from == to || joined[[2]string{from, to}] {
				continue
			}
			joined[[2]string{from, to}] = true
			g.Edges = append(g.Edges, Edge{From: from, To: to, Kind: Needs, Cycle: s.cycle != 0 && s.cycle == need.cycle})
		}
	}
	for i := 1; i < len(g.Nodes); i++ {
		a, z := g.Nodes[i-1], g.Nodes[i]
		if a.Box == z.Box && !joined[[2]string{a.ID, z.ID}] && !joined[[2]string{z.ID, a.ID}] {
			g.Edges = append(g.Edges, Edge{From: a.ID, To: z.ID, Kind: Order})
		}
	}
	return g
}

// MapURL is a project's map in a version.
func MapURL(p *board.Project, v *board.View) string {
	page, query, _ := strings.Cut(board.PageURL(p, v, ""), "?")
	if query != "" {
		query = "?" + query
	}
	return page + "/map" + query
}

// Title is the start of a step's text, up to where it goes into detail: "watcher" of "watcher: fsnotify on every doc".
func Title(text string) string {
	end := len(text)
	for _, sep := range []string{": ", " - ", "; ", " (", ". "} {
		if i := strings.Index(text, sep); i >= 3 && i < end {
			end = i
		}
	}
	return text[:end]
}

func empty() Graph {
	return Graph{Boxes: []Box{}, Nodes: []Node{}, Criteria: []Crit{}, Edges: []Edge{}} // JSON lists, never null
}

func (s *step) node(box string) Node {
	return Node{ID: s.key, Box: box, Label: s.Label(), Title: Title(s.Short), Text: s.Text, State: s.state(), Cycle: s.cycle != 0, Yours: s.Yours && s.Open(), Finish: !s.Open(),
		URL: board.PageURL(s.p, s.v, "") + "#" + s.Anchor, Doc: board.PageURL(s.p, s.v, "roadmap"), Source: s.v.Link("roadmap", s.Line), Missing: s.missing, Notes: s.Notes}
}

func boxID(p *board.Project, phase int) string { return p.ID + "#phase-" + strconv.Itoa(phase) }

// current is the first phase with something left to do, or -1.
func current(v *board.View) int {
	for i, ph := range v.Roadmap.Phases {
		for _, s := range ph.Steps {
			if s.Open() {
				return i
			}
		}
	}
	return -1
}

func progress(ph docs.Phase) (done, total int) {
	for _, s := range ph.Steps {
		if !s.Open() {
			done++
		}
	}
	return done, len(ph.Steps)
}

func phaseLabel(ph docs.Phase) string { return strings.TrimSpace(PhaseID(ph.ID) + " " + ph.Title) }

// PhaseID is a phase's id as its doc has it, or "" for one made from its heading, which the title says already.
func PhaseID(id string) string {
	if len(id) > 4 {
		return ""
	}
	return id
}
