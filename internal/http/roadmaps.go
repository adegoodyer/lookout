package http

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/adegoodyer/overwatch/internal/board"
)

type roadmapsPage struct {
	All    []roadmapLink
	Picked bool // the reader chose one: a small screen shows it and not the list
	Open   *openRoadmap
}

type roadmapLink struct {
	P    *board.Project
	V    *board.View
	URL  string
	On   bool
	Twin bool // another repo has a project of this name
}

type openRoadmap struct {
	P          *board.Project
	Doc        *board.Doc
	ProjectURL string
	Versions   []roadmapVersion // the main checkout and each worktree that changed the roadmap; empty with none of those
}

type roadmapVersion struct {
	Name, URL string
	On        bool
}

func roadmapURL(p *board.Project, checkout string) string {
	u := "/roadmaps/" + url.PathEscape(p.Repo) + "/" + url.PathEscape(p.Name)
	if checkout != "" {
		u += "?v=" + url.QueryEscape(checkout)
	}
	return u
}

// roadmaps is every project's roadmap to read: a list of them, and beside it the one chosen or else the first.
func (s *Server) roadmaps(w http.ResponseWriter, r *http.Request) {
	p := s.livePage("Roadmaps")
	b := s.opts.Boards.Current()
	all := slices.DeleteFunc(slices.Clone(b.Projects), func(p *board.Project) bool { return p.Default() == nil || p.Default().Doc("roadmap") == nil })
	slices.SortStableFunc(all, func(a, z *board.Project) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(z.Name)) // two with one name stay in order of their repos
	})
	out := roadmapsPage{Picked: r.PathValue("project") != ""}
	var open *board.Project
	if out.Picked {
		i := slices.IndexFunc(all, func(p *board.Project) bool { return p.Repo == r.PathValue("repo") && p.Name == r.PathValue("project") })
		if i < 0 {
			s.notFound(w, r)
			return
		}
		open = all[i]
	} else if len(all) > 0 {
		open = all[0]
	}
	named := map[string]int{}
	for _, pr := range all {
		named[pr.Name]++
	}
	for _, pr := range all {
		out.All = append(out.All, roadmapLink{P: pr, V: pr.Default(), URL: roadmapURL(pr, ""), On: pr == open, Twin: named[pr.Name] > 1})
	}
	if open != nil {
		out.Open = openedRoadmap(open, r.URL.Query().Get("v"))
	}
	p.Data = out
	s.render(w, "roadmaps", p)
}

// openedRoadmap is a project's roadmap in one checkout. One that has gone, or never changed the roadmap, gives the default.
func openedRoadmap(p *board.Project, checkout string) *openRoadmap {
	v := p.Default()
	out := &openRoadmap{P: p}
	for _, wt := range p.Worktrees {
		d := wt.Doc("roadmap")
		if d == nil || !d.Changed {
			continue
		}
		if wt.Checkout == checkout {
			v = wt
		}
		out.Versions = append(out.Versions, roadmapVersion{Name: wt.Checkout, URL: roadmapURL(p, wt.Checkout), On: wt.Checkout == checkout || wt == p.Default() && checkout == ""})
	}
	if p.Main != nil && len(out.Versions) > 0 {
		out.Versions = slices.Insert(out.Versions, 0, roadmapVersion{Name: "main checkout", URL: roadmapURL(p, ""), On: v == p.Main})
	}
	out.Doc, out.ProjectURL = v.Doc("roadmap"), board.PageURL(p, v, "")
	return out
}
