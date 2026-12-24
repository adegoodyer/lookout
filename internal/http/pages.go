package http

import (
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/adegoodyer/lookout/internal/board"
	"github.com/adegoodyer/lookout/internal/diff"
)

// Boards is where the pages get the current board and what changed - *board.Live.
type Boards interface {
	Current() *board.Board
	Seq() uint64
	Events() []board.Event
	Notice() string
	Subscribe() (changed <-chan struct{}, done func())
	Counts() (watched, polled uint64)
}

// RepoInfo and TargetInfo are what About shows of the config: paths and hosts, never a token.
type RepoInfo struct{ Name, Path string }
type TargetInfo struct{ Name, Host string }

// row is one project on the overview.
type row struct {
	P *board.Project
	V *board.View
	S board.Summary
}

type overview struct {
	Rows         []row
	Repos        []string
	Statuses     []string
	Repo, Status string
	Sort         string // name, status or progress
	SortParam    string // the same, but empty for the default, so links don't carry it
	Shown, Total int
	Warnings     []string
	ByStatus     map[string]int
	Feed         feed
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	p := s.livePage("Board")
	b := s.opts.Boards.Current()
	q := r.URL.Query()
	o := overview{Repos: b.Repos, Statuses: s.opts.Statuses, Repo: q.Get("repo"), Status: q.Get("status"), Sort: q.Get("sort"),
		Total: len(b.Projects), Warnings: b.Warnings, ByStatus: map[string]int{}}
	for _, pr := range b.Projects {
		v := pr.Default()
		if v == nil {
			continue
		}
		o.ByStatus[v.Summary.Status]++
		if (o.Repo != "" && pr.Repo != o.Repo) || (o.Status != "" && v.Summary.Status != o.Status) {
			continue
		}
		o.Rows = append(o.Rows, row{P: pr, V: v, S: v.Summary})
	}
	rank := map[string]int{}
	for i, st := range s.opts.Statuses {
		rank[st] = i
	}
	switch o.Sort {
	case "status":
		sort.SliceStable(o.Rows, func(i, j int) bool {
			return statusRank(rank, o.Rows[i].S.Status) < statusRank(rank, o.Rows[j].S.Status)
		})
	case "progress":
		sort.SliceStable(o.Rows, func(i, j int) bool { return fraction(o.Rows[i].S) < fraction(o.Rows[j].S) })
	default:
		o.Sort = "name"
	}
	if o.Sort != "name" {
		o.SortParam = o.Sort
	}
	o.Shown = len(o.Rows)
	o.Feed = s.feed(b, onOverview, nil)
	p.Data = o
	s.render(w, "index", p)
}

func statusRank(rank map[string]int, st string) int {
	if r, ok := rank[st]; ok {
		return r
	}
	return len(rank) // no status: last
}

func fraction(s board.Summary) float64 {
	if s.StepsTotal == 0 {
		return 2 // nothing planned sorts after everything with a plan
	}
	return float64(s.StepsDone) / float64(s.StepsTotal)
}

type projectPage struct {
	P     *board.Project
	V     *board.View
	Doc   *board.Doc // the open tab on a doc page
	Query string     // ?v=<checkout> to keep on links, or ""
	Feed  feed
	Diff  bool // show what the worktree changed, not the doc
	Hunks []diff.Hunk
	Gone  string // the worktree asked for, when it has no version of this project any more; the main one shows instead
	Ended bool   // and the worktree itself was removed
	live  page

	Decisions  bool       // the list of decision records is open
	Prev, Next *board.Doc // the records either side of the open one
}

// decisions lists every decision record of a project.
func (s *Server) decisions(w http.ResponseWriter, r *http.Request) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	pp.Decisions = true
	p := pp.live
	p.Title = "Decisions - " + pp.P.Name
	p.Data = pp
	s.render(w, "decisions", p)
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	p := pp.live
	p.Title = pp.P.Name
	pp.Feed = s.feed(s.opts.Boards.Current(), onOverview, func(e board.Event) bool { return e.Repo == pp.P.Repo && e.Project == pp.P.Name })
	pp.Feed.Repos, pp.Feed.One = false, true
	p.Data = pp
	s.render(w, "project", p)
}

func (s *Server) doc(w http.ResponseWriter, r *http.Request) {
	pp, ok := s.lookup(w, r)
	if !ok {
		return
	}
	pp.Doc = pp.V.Doc(r.PathValue("key"))
	if pp.Doc == nil {
		s.notFound(w, r)
		return
	}
	if pp.Doc.Changed && r.URL.Query().Get("diff") != "" {
		pp.Diff = true
		if pp.Doc.Base != nil && pp.Doc.Problem == "" {
			pp.Hunks = diff.Words(string(pp.Doc.Base), pp.Doc.Text())
		}
	}
	if pp.Doc.ADR != nil {
		all := pp.V.Records()
		for i, d := range all {
			if d != pp.Doc {
				continue
			}
			if i > 0 {
				pp.Prev = all[i-1]
			}
			if i+1 < len(all) {
				pp.Next = all[i+1]
			}
		}
	}
	p := pp.live
	p.Title = pp.Doc.Title + " - " + pp.P.Name
	p.Data = pp
	s.render(w, "doc", p)
}

// lookup finds the project and the version a request names, answering 404 itself when either is missing.
func (s *Server) lookup(w http.ResponseWriter, r *http.Request) (projectPage, bool) {
	live := s.livePage("")
	b := s.opts.Boards.Current()
	p := b.Project(r.PathValue("repo"), r.PathValue("project"))
	if p == nil {
		s.notFound(w, r)
		return projectPage{}, false
	}
	checkout := r.URL.Query().Get("v")
	v, gone := p.Version(checkout), ""
	if v == nil && p.Main != nil {
		// its changes were merged or undone, or it was removed: the feed and open pages still point at it
		v, gone = p.Main, checkout
	}
	if v == nil {
		s.notFound(w, r)
		return projectPage{}, false
	}
	pp := projectPage{P: p, V: v, Gone: gone, Ended: true, live: live}
	for _, c := range b.Checkouts {
		if c.Repo == p.Repo && c.Name == gone {
			pp.Ended = false
		}
	}
	if v.Worktree {
		pp.Query = "?v=" + url.QueryEscape(v.Checkout)
	}
	return pp, true
}

type aboutPage struct {
	Repos   []RepoInfo
	Targets []TargetInfo
}

func (s *Server) about(w http.ResponseWriter, _ *http.Request) {
	p := s.page("About")
	p.Data = aboutPage{Repos: s.opts.RepoInfo, Targets: s.opts.Targets}
	s.render(w, "about", p)
}

// notFound is lookout's own 404 page, for every path no route claims.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/img/") {
		http.NotFound(w, r)
		return
	}
	p := s.page("Not found")
	s.renderStatus(w, http.StatusNotFound, "notfound", p)
}
