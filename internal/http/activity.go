package http

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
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
	Repos  bool     // name each event's repo: there is more than one
	Kinds  []choice // the kinds of change to choose from, the chosen one On
	Kind   string   // the chosen kind; empty is all
	One    bool     // every event is about the page's own project, so none needs to name it
}

// choice is one value of a filter.
type choice struct {
	Label, URL string
	On         bool
}

// kinds are the filter's kinds of change, in order, by the name in the address.
var kinds = []struct{ Key, Label string }{{"progress", "Progress"}, {"decisions", "Decisions"}, {"docs", "Docs"}, {"git", "Git"}}

func kindOf(e board.Event) string {
	switch e.Kind {
	case "step-done", "criterion-ticked", "status":
		return "progress"
	case "adr-status", "question-closed":
		return "decisions"
	case "commit", "worktree-opened", "worktree-removed":
		return "git"
	}
	return "docs"
}

// with is the page's address with one of its settings changed, or taken out when value is empty.
func with(r *http.Request, key, value string) string {
	q := r.URL.Query()
	q.Del("page") // another filter starts at its first page
	if q.Del(key); value != "" {
		q.Set(key, value)
	}
	u := url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
	return u.String()
}

func (s *Server) feed(r *http.Request, b *board.Board, most int, keep func(board.Event) bool) feed {
	chosen := r.URL.Query().Get("change")
	if !slices.ContainsFunc(kinds, func(k struct{ Key, Label string }) bool { return k.Key == chosen }) {
		chosen = ""
	}
	f := feed{Notice: s.opts.Boards.Notice(), Repos: len(b.Repos) > 1, Kind: chosen}
	f.Kinds = []choice{{"All", with(r, "change", ""), chosen == ""}}
	for _, k := range kinds {
		f.Kinds = append(f.Kinds, choice{k.Label, with(r, "change", k.Key), chosen == k.Key})
	}
	for _, e := range s.opts.Boards.Events() {
		if chosen != "" && kindOf(e) != chosen || keep != nil && !keep(e) {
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

// perPage is how many events a page of Activity has.
const perPage = 50

type activityPage struct {
	feed
	Projects        []choice
	Project         string // the chosen one; empty is all
	Newer, Older    string
	Page, Pages     int
	From, To, Total int
	Days            int  // how long events are kept, 0 for no limit
	Saved           bool // they outlive a restart
}

// about is what an event is about, as the filter names it: its project, or its repo for a worktree's own events.
func about(e board.Event) string { return strings.TrimSuffix(e.Repo+"/"+e.Project, "/") }

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	p := s.livePage("Activity")
	b := s.opts.Boards.Current()
	project := r.URL.Query().Get("project")
	names := map[string]string{}
	for _, e := range s.opts.Boards.Events() {
		names[about(e)] = e.Project
		if e.Project == "" {
			names[about(e)] = e.Repo + " worktrees"
		} else if len(b.Repos) > 1 && e.Project != e.Repo {
			names[about(e)] = e.Project + " (" + e.Repo + ")"
		}
	}
	if names[project] == "" {
		project = ""
	}
	all := s.feed(r, b, 0, func(e board.Event) bool { return project == "" || about(e) == project })
	out := activityPage{feed: all, Total: len(all.Events), Pages: max(1, (len(all.Events)+perPage-1)/perPage)}
	out.Days, out.Saved = s.opts.Boards.KeepDays()
	out.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	out.Page = min(max(out.Page, 1), out.Pages)
	out.From = (out.Page-1)*perPage + 1
	out.To = min(out.Page*perPage, out.Total)
	out.Events = all.Events[out.From-1 : out.To]
	out.Project = names[project]
	for key, name := range names {
		out.Projects = append(out.Projects, choice{name, with(r, "project", key), key == project})
	}
	slices.SortFunc(out.Projects, func(a, z choice) int { return alphabetical(a.Label, z.Label) })
	out.Projects = append([]choice{{"All", with(r, "project", ""), project == ""}}, out.Projects...)
	out.Newer, out.Older = with(r, "page", strconv.Itoa(out.Page-1)), with(r, "page", strconv.Itoa(out.Page+1))
	p.Data = out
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

// worktreeGroup is the worktrees of one repo or, latest first, of them all.
type worktreeGroup struct {
	Repo      string
	Worktrees []worktree
}

// worktrees lists them by repo, both in alphabetical order, or with ?sort=latest the latest worked on first.
func (s *Server) worktrees(w http.ResponseWriter, r *http.Request) {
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
	latest := r.URL.Query().Get("sort") == "latest"
	var groups []worktreeGroup
	if latest {
		sort.SliceStable(out, func(i, j int) bool { return out[i].C.Active.After(out[j].C.Active) })
		if len(out) > 0 {
			groups = []worktreeGroup{{Worktrees: out}}
		}
	} else {
		slices.SortStableFunc(out, func(a, z worktree) int {
			return cmp.Or(alphabetical(a.C.Repo, z.C.Repo), alphabetical(a.C.Name, z.C.Name))
		})
		for _, wt := range out {
			if n := len(groups); n == 0 || groups[n-1].Repo != wt.C.Repo {
				groups = append(groups, worktreeGroup{Repo: wt.C.Repo})
			}
			g := &groups[len(groups)-1]
			g.Worktrees = append(g.Worktrees, wt)
		}
	}
	p.Data = struct {
		Groups []worktreeGroup
		Latest bool
		Notice string
	}{groups, latest, s.opts.Boards.Notice()}
	s.render(w, "worktrees", p)
}

func alphabetical(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
}
