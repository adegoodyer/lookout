package http

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/adegoodyer/lookout/internal/board"
	"github.com/adegoodyer/lookout/internal/boardsync"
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

	Repos bool // name its repo: there is more than one
}

// plain is a project with only decisions and docs to show: no status, steps, criteria or open questions.
func (r row) plain() bool {
	return r.S.Status == "" && r.S.StepsTotal == 0 && r.S.UATTotal == 0 && r.S.QuestionsOpen == 0
}

// latest is the newest change, for the top of the overview.
type latest struct {
	Time       time.Time
	Name, Text string
	URL        string
}

type overview struct {
	Rows         []row
	Others       []row // the plain ones, in a table with fewer columns
	Repos        []string
	Statuses     []string
	Repo, Status string
	SortParam    string // the sort as links carry it: "" for the default, "-steps" for descending
	Cols         []column
	OtherCols    []column
	Warned       bool // only projects with warnings
	Filters      int  // how many are on
	Shown, Total int
	Warnings     []string
	ByStatus     map[string]int
	Feed         feed

	// across every project, whatever the filters
	Waiting        int // projects whose next step is the reader's
	Found, FoundIn int // warnings, and how many projects have them
	Latest         latest
}

// Link is the overview as it is now with some of its query changed: Link "status" "live". An empty value drops one.
func (o overview) Link(pairs ...string) template.URL {
	v := url.Values{}
	set := func(k, x string) {
		v.Del(k)
		if x != "" {
			v.Set(k, x)
		}
	}
	set("repo", o.Repo)
	set("status", o.Status)
	set("sort", o.SortParam)
	if o.Warned {
		set("checks", "warnings")
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		set(pairs[i], pairs[i+1])
	}
	if len(v) == 0 {
		return "/"
	}
	return template.URL("/?" + v.Encode()) //nolint:gosec // built from url.Values, so it is a plain query
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	p := s.livePage("Board")
	b := s.opts.Boards.Current()
	q := r.URL.Query()
	o := overview{Repos: b.Repos, Statuses: s.opts.Statuses, Repo: q.Get("repo"), Status: q.Get("status"),
		Warned: q.Get("checks") == "warnings", Total: len(b.Projects), Warnings: b.Warnings, ByStatus: map[string]int{}}
	for _, on := range []string{o.Repo, o.Status} {
		if on != "" {
			o.Filters++
		}
	}
	if o.Warned {
		o.Filters++
	}
	for _, pr := range b.Projects {
		v := pr.Default()
		if v == nil {
			continue
		}
		o.ByStatus[v.Summary.Status]++
		if n := v.Summary.Next; n != nil && n.Yours {
			o.Waiting++
		}
		if n := v.Summary.Warnings; n > 0 {
			o.Found += n
			o.FoundIn++
		}
		if at := pr.Modified(); at.After(o.Latest.Time) {
			o.Latest = latest{Time: at, Name: pr.Name, Text: "docs saved", URL: board.PageURL(pr, v, "")}
		}
		if (o.Repo != "" && pr.Repo != o.Repo) || (o.Status != "" && v.Summary.Status != o.Status) || (o.Warned && v.Summary.Warnings == 0) {
			continue
		}
		if r := (row{P: pr, V: v, S: v.Summary, Repos: len(b.Repos) > 1}); r.plain() {
			o.Others = append(o.Others, r)
		} else {
			o.Rows = append(o.Rows, r)
		}
	}
	key, desc := parseSort(q.Get("sort"))
	s.sortRows(o.Rows, key, desc)
	s.sortRows(o.Others, key, desc)
	o.SortParam = sortParam(key, desc)
	o.Cols = columns(key, desc, o.Link)
	for _, c := range o.Cols {
		switch c.Key {
		case "name", "decisions", "checks", "changed":
			o.OtherCols = append(o.OtherCols, c)
		}
	}
	o.Shown = len(o.Rows) + len(o.Others)
	o.Feed = s.feed(b, onOverview, nil)
	if len(o.Feed.Events) > 0 { // what changed says more than when a file was saved
		e := o.Feed.Events[0]
		o.Latest = latest{Time: e.Time, Name: e.Project, Text: e.Text, URL: e.URL}
		if e.Project == "" {
			o.Latest.Name = e.Repo
		}
	}
	p.Data = o
	s.render(w, "index", p)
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

	Sync []boardsync.Status // how it stands with each sync target; none for a worktree's version, which is never sent
	CSRF string

	Map        bool       // the map is open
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
	if s.opts.Sync != nil && pp.P.Main != nil && !pp.V.Worktree {
		pp.Sync, pp.CSRF = s.opts.Sync.Status(pp.P.Repo, pp.P.Name), s.csrf
	}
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
