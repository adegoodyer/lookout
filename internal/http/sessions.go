package http

import (
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/prompts"
	"github.com/adegoodyer/overwatch/internal/repos"
	"github.com/adegoodyer/overwatch/internal/sessions"
)

// Sessions is the running Claude Code sessions.
type Sessions interface {
	Current() []sessions.Session
	Dismiss(id string) (bool, error)
}

// Prompts is the permission prompts waiting for an answer.
type Prompts interface {
	Current() []prompts.Prompt
	Answer(id string, allow bool) (bool, error)
	Reply(id string, replies []prompts.Reply) (bool, error)
}

// question is a prompt with what its form needs.
type question struct {
	prompts.Prompt
	Token string
	Quick []string
}

// Simple is one question with one answer, which takes a single click.
func (q question) Simple() bool { return len(q.Questions) == 1 && !q.Questions[0].Multi }

// Said is what Claude says the tool call is for.
func (q question) Said() string {
	for _, f := range q.Fields {
		if f.Name == "description" {
			return f.Value
		}
	}
	return ""
}

// Long are the fields that need room of their own, and Short the rest: together with Said they are all of them.
func (q question) Long() []prompts.Field  { return q.sized(true) }
func (q question) Short() []prompts.Field { return q.sized(false) }

func (q question) sized(long bool) []prompts.Field {
	var out []prompts.Field
	said := false
	for _, f := range q.Fields {
		if f.Name == "description" && !said {
			said = true
			continue
		}
		if long == (f.Name == "command" || len(f.Value) > 60 || strings.Contains(f.Value, "\n")) {
			out = append(out, f)
		}
	}
	return out
}

// quick are the replies that fit any question.
var quick = []string{"Go with your recommendation", "Not now", "Explain more before I decide"}

// work is a session with what it is working on, as far as its last path says.
type work struct {
	sessions.Session
	CSRF     string // for its Dismiss button; empty while it is working
	OpenURL  string // the page with its card open, or without it when it is
	Shown    bool   // the reader opened its card
	Bars     []bar
	Told     string // its timeline in words
	Prompts  []question
	P        *board.Project
	V        *board.View
	Worktree string
	Repo     string // when it is in a repo and no project
}

// Blocked is whether the session can't go on without the reader.
func (w work) Blocked() bool {
	return w.State == sessions.Waiting || w.Asks && w.State == sessions.Idle && w.Running == 0
}

var (
	// the only links to VS Code that are made: they come from files, and a link can do more than open a window
	vscodeWindow = regexp.MustCompile(`^vscode://(file|vscode-remote/wsl(\+|%2B)[\w.-]+)/[^?#"'<>\s]*$`)
	sessionID    = regexp.MustCompile(`^[\w-]{1,100}$`)
)

// WindowURL is the link that brings up the session's VS Code window, if it is in one.
func (w work) WindowURL() template.URL {
	if !vscodeWindow.MatchString(w.Link) || !sessionID.MatchString(w.ID) {
		return ""
	}
	return template.URL(w.Link) //nolint:gosec // matched just above
}

// ChatURL is the link that opens the session in the VS Code window used last. In any other window than its own it would
// start a second copy of the chat, so the page follows WindowURL first.
func (w work) ChatURL() template.URL {
	return template.URL("vscode://anthropic.claude-code/open?session=" + url.QueryEscape(w.ID)) //nolint:gosec // escaped
}

// Elsewhere says where to answer a session that waits and has nothing to answer here.
func (w work) Elsewhere() string {
	if w.State != sessions.Waiting || len(w.Prompts) > 0 {
		return ""
	}
	in := "in VS Code"
	if !strings.HasPrefix(w.Window, "VS Code") {
		in = "in its terminal"
	}
	switch {
	case strings.HasPrefix(w.For, "you "): // after an error: a message of the reader's own
		return ""
	case w.Muted:
		return "Answer it " + in + ". This session has touched a folder you keep out of Overwatch, so what it asks isn't shown here."
	}
	return "Answer it " + in + "."
}

// Step is where the project is.
func (w work) Step() *docs.Step {
	if w.V == nil {
		return nil
	}
	return w.V.Summary.Next
}

// URL is the project's page, in the worktree's version when it has one.
func (w work) URL() string { return board.PageURL(w.P, w.V, "") }

type free struct {
	P    *board.Project
	V    *board.View
	Step *docs.Step
	URL  string
}

// quietAfter is how long a session that finished its turn stays among those that need the reader.
const quietAfter = 4 * time.Hour

type homePage struct {
	Needs, Read, Working []work // Read: finished, with nothing asked
	Quiet                []work // empty, or finished long ago: probably closed, or left for another day
	Free                 []free
	Runs                 []work // those in the timeline: Needs, Read and Working
	Cards                []work // over the page: the chosen session, then those with a prompt to answer, the oldest first
	Scale                scale
	Notice               string
	Feed                 feed
}

// home is the running sessions, those that need the reader first. Without a sessions directory it is the reader's steps.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if s.opts.Sessions == nil {
		s.yours(w, r)
		return
	}
	p := s.livePage("Sessions")
	b := s.opts.Boards.Current()
	out := homePage{Notice: s.opts.Boards.Notice(), Feed: s.feed(r, b, onOverview, nil), Scale: newScale(r)}
	asked := map[string][]question{}
	if s.opts.Prompts != nil {
		for _, q := range s.opts.Prompts.Current() {
			asked[q.Session] = append(asked[q.Session], question{q, s.csrf, quick})
		}
	}
	taken := map[*board.Project]bool{}
	for _, one := range s.opts.Sessions.Current() {
		k := place(b, one)
		k.Prompts = asked[one.ID]
		if len(k.Prompts) > 0 { // whatever else the session or its agents are doing
			k.State, k.For, k.Since = sessions.Waiting, "permission", k.Prompts[0].Since
			if len(k.Prompts[0].Questions) > 0 {
				k.For = "an answer"
			}
			one = k.Session
		}
		if one.State == sessions.Waiting || one.State == sessions.Idle && one.Running == 0 {
			k.CSRF = s.csrf
		}
		if one.State == sessions.Idle && one.Running == 0 && (one.Empty || time.Since(one.Since) > quietAfter) {
			out.Quiet = append(out.Quiet, k)
			continue
		}
		if k.P != nil {
			taken[k.P] = true
		}
		// one with tasks still going comes back by itself when they end
		if one.State == sessions.Busy || one.State == sessions.Idle && one.Running > 0 {
			out.Working = append(out.Working, k)
		} else if k.Blocked() {
			out.Needs = append(out.Needs, k)
		} else {
			out.Read = append(out.Read, k)
		}
	}
	longest := func(a, z work) int { return a.Since.Compare(z.Since) }
	slices.SortStableFunc(out.Working, longest)
	slices.SortStableFunc(out.Read, longest)
	slices.SortStableFunc(out.Quiet, func(a, z work) int { return longest(z, a) })
	slices.SortStableFunc(out.Needs, func(a, z work) int {
		if a.State != z.State {
			return strings.Compare(z.State, a.State) // waiting before idle: it is stopped halfway
		}
		return longest(a, z)
	})
	for _, pr := range b.Projects {
		if v := pr.Default(); v != nil && !taken[pr] && v.Summary.Next != nil && v.Summary.Stage != "retired" {
			out.Free = append(out.Free, free{P: pr, V: v, Step: v.Summary.Next, URL: board.PageURL(pr, v, "") + "#" + v.Summary.Next.Anchor})
		}
	}
	slices.SortStableFunc(out.Free, func(a, z free) int { return z.P.Modified().Compare(a.P.Modified()) })
	out.Runs = slices.Concat(out.Needs, out.Read, out.Working)
	chosen := r.URL.Query().Get("open")
	for _, list := range [][]work{out.Runs, out.Quiet} {
		for i := range list {
			w := &list[i]
			w.Bars, w.Told, w.OpenURL = out.Scale.bars(*w), out.Scale.told(*w), with(r, "open", w.ID)
			if w.ID == chosen { // its line and its card close it again
				w.Shown, w.OpenURL = true, with(r, "open", "")
				out.Cards = append(out.Cards, *w)
			}
		}
	}
	for _, w := range out.Runs {
		if len(w.Prompts) > 0 && w.ID != chosen {
			out.Cards = append(out.Cards, w)
		}
	}
	p.Data, p.Count = out, len(out.Needs)
	s.render(w, "sessions", p)
}

// answer allows or denies one permission prompt, or answers its questions.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	if !s.formOK(w, r) {
		return
	}
	var ok bool
	var err error
	id, given := r.PathValue("id"), r.PostForm.Get("answer")
	switch given {
	case "allow", "deny":
		ok, err = s.opts.Prompts.Answer(id, given == "allow")
	case "reply":
		replies, fine := s.replies(id, r.PostForm)
		if !fine {
			http.Error(w, "every question needs an answer - go back and pick or write one", http.StatusBadRequest)
			return
		}
		ok, err = s.opts.Prompts.Reply(id, replies)
	default:
		http.Error(w, "the answer is allow, deny or reply", http.StatusBadRequest)
		return
	}
	switch {
	case err != nil:
		s.opts.Log.Error("the answer couldn't be saved", "error", err.Error())
		http.Error(w, "the answer couldn't be saved, so answer in VS Code - see Overwatch's log", http.StatusInternalServerError)
		return
	case ok:
		s.opts.Log.Info("prompt answered", "answer", given)
	}
	// one that is no longer open was answered in Claude Code: the home page shows how it is now
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// replies reads a form's answers: q0 has the options picked for the first question and t0 the words written for it, and
// quick is one of the ready-made replies, for them all. A prompt that has gone has no questions, which is fine.
func (s *Server) replies(id string, form url.Values) ([]prompts.Reply, bool) {
	open := s.opts.Prompts.Current()
	i := slices.IndexFunc(open, func(p prompts.Prompt) bool { return p.ID == id })
	if i < 0 {
		return nil, true
	}
	ready := ""
	if form.Has("quick") {
		n, err := strconv.Atoi(form.Get("quick"))
		if err != nil || n < 0 || n >= len(quick) {
			return nil, false
		}
		ready = quick[n]
	}
	out := make([]prompts.Reply, len(open[i].Questions))
	for q := range out {
		if ready != "" {
			out[q].Text = ready
			continue
		}
		n := strconv.Itoa(q)
		for _, v := range form["q"+n] {
			p, err := strconv.Atoi(v)
			if err != nil {
				return nil, false
			}
			out[q].Picks = append(out[q].Picks, p)
		}
		out[q].Text = strings.TrimSpace(form.Get("t" + n))
		if out[q].Text != "" && !open[i].Questions[q].Multi {
			out[q].Picks = nil // words of the reader's own replace the option
		}
		if out[q].Text == "" && len(out[q].Picks) == 0 {
			return nil, false
		}
	}
	return out, true
}

// dismiss takes a session off the home page until it next does something.
func (s *Server) dismiss(w http.ResponseWriter, r *http.Request) {
	if !s.formOK(w, r) {
		return
	}
	// one that has gone or started again since the page was made needs nothing: the home page shows how it is now
	if _, err := s.opts.Sessions.Dismiss(r.PathValue("id")); err != nil {
		s.opts.Log.Error("the dismissed sessions couldn't be saved", "error", err.Error())
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// place finds the project a session's path is in. A path can be in two repos, one inside the other as a submodule: the
// one where the project has a plan wins, then the inner one.
func place(b *board.Board, one sessions.Session) work {
	out := work{Session: one}
	in := slices.DeleteFunc(slices.Clone(b.Checkouts), func(c *repos.Checkout) bool { return !within(c.Path, one.Path) })
	slices.SortStableFunc(in, func(a, z *repos.Checkout) int { return len(z.Path) - len(a.Path) })
	for _, c := range in {
		p := projectAt(b, c, one.Path)
		if out.Repo == "" {
			out.Repo, out.Worktree = c.Repo, c.Name
		}
		if p == nil {
			continue
		}
		v := p.Version(c.Name)
		if v == nil {
			v = p.Default()
		}
		if planned := v.Summary.StepsTotal > 0; out.P == nil || planned {
			out.P, out.V, out.Repo, out.Worktree = p, v, c.Repo, c.Name
			if planned {
				break
			}
		}
	}
	return out
}

// projectAt is the project of a checkout that holds the path or, for a path outside them all in a worktree, the only one
// the worktree changes.
func projectAt(b *board.Board, c *repos.Checkout, path string) *board.Project {
	var best, changed *board.Project
	most, many := -1, 0
	for _, p := range b.Projects {
		if p.Repo != c.Repo || p.Default() == nil {
			continue
		}
		if dir := filepath.Join(c.Path, filepath.FromSlash(p.Default().Dir)); within(dir, path) && len(dir) > most {
			best, most = p, len(dir)
		}
		if c.Kind == repos.Worktree && slices.ContainsFunc(p.Worktrees, func(v *board.View) bool { return v.Checkout == c.Name }) {
			changed, many = p, many+1
		}
	}
	if best == nil && many == 1 {
		return changed
	}
	return best
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && path != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
