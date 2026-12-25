package http

import (
	"net/http"
	"sort"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/repos"
)

// onOverview is how many events the home page and a project's page show; Activity has them all.
const onOverview = 8

// feed is a list of events for a page.
type feed struct {
	Events []board.Event
	More   bool // Activity has more
	Notice string
	Repos  bool // name each event's repo: there is more than one
	One    bool // every event is about the page's own project, so none needs to name it
}

func (s *Server) feed(b *board.Board, most int, keep func(board.Event) bool) feed {
	f := feed{Notice: s.opts.Boards.Notice(), Repos: len(b.Repos) > 1}
	for _, e := range s.opts.Boards.Events() {
		if keep != nil && !keep(e) {
			continue
		}
		if most > 0 && len(f.Events) == most {
			f.More = true
			break
		}
		f.Events = append(f.Events, e)
	}
	return f
}

func (s *Server) activity(w http.ResponseWriter, _ *http.Request) {
	p := s.livePage("Activity")
	p.Data = s.feed(s.opts.Boards.Current(), 0, nil)
	s.render(w, "activity", p)
}

// worktree is one linked worktree on the Worktrees page.
type worktree struct {
	C        *repos.Checkout
	Active   bool
	Projects []worktreeProject
}

type worktreeProject struct {
	P *board.Project
	V *board.View
}

func (s *Server) worktrees(w http.ResponseWriter, _ *http.Request) {
	p := s.livePage("Worktrees")
	b := s.opts.Boards.Current()
	var out []worktree
	for _, c := range b.Checkouts {
		if c.Kind != repos.Worktree {
			continue
		}
		wt := worktree{C: c, Active: time.Since(c.Active) < board.ActiveFor}
		for _, pr := range b.Projects {
			if pr.Repo != c.Repo {
				continue
			}
			for _, v := range pr.Worktrees {
				if v.Checkout == c.Name {
					wt.Projects = append(wt.Projects, worktreeProject{pr, v})
				}
			}
		}
		out = append(out, wt)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].C.Active.After(out[j].C.Active) })
	p.Data = struct {
		Worktrees []worktree
		Repos     bool
		Notice    string
	}{out, len(b.Repos) > 1, s.opts.Boards.Notice()}
	s.render(w, "worktrees", p)
}
