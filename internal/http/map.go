package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/graph"
)

// mapPage is a map, or the same graph as a list on a page of its own: the list also reaches a reader the drawing doesn't.
type mapPage struct {
	View     string // map or list
	MapURL   string
	ListURL  string
	GraphURL string
	Criteria bool // there are some to switch on
	List     []mapList
	projectPage
}

type mapList struct {
	graph.Box
	Rows []mapRow
}

type mapRow struct {
	graph.Node
	Needs []string // what it needs, by number, with the project's name when it is another's
}

func (s *Server) projectMap(w http.ResponseWriter, r *http.Request)  { s.projectSteps(w, r, "map") }
func (s *Server) projectList(w http.ResponseWriter, r *http.Request) { s.projectSteps(w, r, "list") }

// movedTo leads from a page's old last part to its new one, in the same version of the project.
func movedTo(old, now string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		to := strings.TrimSuffix(r.URL.EscapedPath(), old) + now
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
	}
}

func (s *Server) projectSteps(w http.ResponseWriter, r *http.Request, view string) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	pp.Phases = true
	g := graph.Project(s.opts.Boards.Current(), pp.P, pp.V)
	at := func(page string) string {
		path, query, found := strings.Cut(board.PageURL(pp.P, pp.V, ""), "?")
		if found {
			query = "?" + query
		}
		return path + "/" + page + query
	}
	p := pp.live
	p.Title = phasesTitle(view) + " - " + pp.P.Name
	s.renderSteps(w, view, p, mapPage{MapURL: at("phases/map"), ListURL: at("phases"), GraphURL: at("graph.json"), Criteria: len(g.Criteria) > 0, List: listed(g), projectPage: pp})
}

func (s *Server) portfolioMap(w http.ResponseWriter, _ *http.Request) {
	s.portfolioPhases(w, "map", s.livePage(phasesTitle("map")))
}
func (s *Server) portfolioList(w http.ResponseWriter, _ *http.Request) {
	s.portfolioPhases(w, "list", s.livePage(phasesTitle("list")))
}

func (s *Server) portfolioPhases(w http.ResponseWriter, view string, p page) {
	s.renderSteps(w, view, p, mapPage{MapURL: "/phases/map", ListURL: "/phases", GraphURL: "/graph.json", List: listed(graph.Portfolio(s.opts.Boards.Current()))})
}

func phasesTitle(view string) string {
	if view == "map" {
		return "Phases map"
	}
	return "Phases"
}

func (s *Server) renderSteps(w http.ResponseWriter, view string, p page, d mapPage) {
	d.View = view
	p.Data = d
	p.Canvas = view == "map" && len(d.List) > 0
	s.render(w, view, p)
}

func (s *Server) projectGraph(w http.ResponseWriter, r *http.Request) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	writeJSON(w, graph.Project(s.opts.Boards.Current(), pp.P, pp.V))
}

func (s *Server) portfolioGraph(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, graph.Portfolio(s.opts.Boards.Current()))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func listed(g graph.Graph) []mapList {
	box, boxes := map[string]int{}, make([]mapList, len(g.Boxes))
	for i, b := range g.Boxes {
		box[b.ID], boxes[i].Box = i, b
	}
	nodes := map[string]graph.Node{}
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	needs := map[string][]string{}
	for _, e := range g.Edges {
		if e.Kind != graph.Needs {
			continue
		}
		from, to := nodes[e.From], nodes[e.To]
		name := from.Label
		if name == "" {
			name = from.Title
		}
		if a, b := g.Boxes[box[from.Box]], g.Boxes[box[to.Box]]; a.Group != b.Group {
			name = a.Project + " " + name
		}
		needs[e.To] = append(needs[e.To], name)
	}
	for _, n := range g.Nodes {
		l := &boxes[box[n.Box]]
		l.Rows = append(l.Rows, mapRow{Node: n, Needs: append(needs[n.ID], n.Missing...)})
	}
	return boxes
}
