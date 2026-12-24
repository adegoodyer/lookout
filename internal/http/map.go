package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/adegoodyer/lookout/internal/graph"
)

// mapPage is a map and the same graph as a list, for a reader the drawing doesn't reach.
type mapPage struct {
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

func (s *Server) projectMap(w http.ResponseWriter, r *http.Request) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	pp.Map = true
	g := graph.Project(s.opts.Boards.Current(), pp.P, pp.V)
	path, query, _ := strings.Cut(graph.MapURL(pp.P, pp.V), "?")
	if query != "" {
		query = "?" + query
	}
	p := pp.live
	p.Title = "Map - " + pp.P.Name
	p.Data = mapPage{GraphURL: strings.TrimSuffix(path, "/map") + "/graph.json" + query, Criteria: len(g.Criteria) > 0, List: listed(g), projectPage: pp}
	s.render(w, "map", p)
}

func (s *Server) portfolioMap(w http.ResponseWriter, _ *http.Request) {
	p := s.livePage("Map")
	p.Data = mapPage{GraphURL: "/graph.json", List: listed(graph.Portfolio(s.opts.Boards.Current()))}
	s.render(w, "map", p)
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
