// Package search finds a step, criterion, decision, question or heading by the words in it. The index is made from a
// board and never changes: a new board gets a new index, so a search never sees half of a change.
package search

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/adegoodyer/overwatch/internal/board"
)

// The kinds of result, in the order they show when nothing else decides.
const (
	KindProject   = "Projects"
	KindStep      = "Steps"
	KindCriterion = "Criteria"
	KindDecision  = "Decisions"
	KindQuestion  = "Questions"
	KindHeading   = "Headings"
)

var kindOrder = map[string]int{KindProject: 0, KindStep: 1, KindCriterion: 2, KindDecision: 3, KindQuestion: 4, KindHeading: 5}

const (
	// Most is how many results a search returns; Total says how many there were.
	Most     = 60
	maxWords = 10
	nearby   = 8   // more than how well a word fits decides, less than a number or a project named
	excerpt  = 160 // how much of a long text a result shows
)

// Entry is one thing that can be found.
type Entry struct {
	Kind     string
	Repo     string
	Project  string
	Worktree string // set when only that worktree has it as it is here
	ID       string // 3.1, 0004 - or "" for a heading
	Where    string // the doc a heading is in
	State    string // done, to do, accepted - in words
	Text     string
	URL      string

	page                       string // its project's page, whatever the version
	text, id, project, context string // lower case, for matching
}

// Index is every entry of one board.
type Index struct{ entries []Entry }

// New indexes a board: each project's default version, then what each worktree has that differs from it.
func New(b *board.Board) *Index {
	x := &Index{}
	for _, p := range b.Projects {
		base := p.Default()
		if base == nil {
			continue
		}
		type key struct{ kind, id, where, state, text string }
		known := map[key]bool{}
		add := func(v *board.View, first bool, e Entry) {
			k := key{e.Kind, e.ID, e.Where, e.State, e.Text}
			if e.Text == "" || (!first && known[k]) {
				return
			}
			known[k] = true
			e.Repo, e.Project = p.Repo, p.Name
			e.page = "/p/" + url.PathEscape(p.Repo) + "/" + url.PathEscape(p.Name)
			if v.Worktree {
				e.Worktree = v.Checkout
			}
			e.text, e.id = strings.ToLower(e.Text), strings.ToLower(e.ID)
			e.project = strings.ToLower(p.Name)
			e.context = strings.ToLower(p.Repo + " " + p.Name + " " + e.ID + " " + e.Where + " " + e.Kind + " " + e.Worktree)
			x.entries = append(x.entries, e)
		}
		view := func(v *board.View, first bool) {
			page := board.PageURL(p, v, "")
			if first {
				add(v, first, Entry{Kind: KindProject, State: v.Summary.Status, Text: p.Name, URL: page})
			}
			for _, ph := range v.Roadmap.Phases {
				for _, s := range ph.Steps {
					add(v, first, Entry{Kind: KindStep, ID: s.Label(), State: state(s.Done, s.Skipped, "done", "set aside"), Text: s.Text, URL: page + "#" + s.Anchor})
				}
			}
			for _, ph := range v.UAT.Phases {
				for _, c := range ph.Criteria {
					add(v, first, Entry{Kind: KindCriterion, ID: c.Label(), State: state(c.Ticked, c.NA, "ticked", "N/A"), Text: c.Text, URL: page + "#" + c.Anchor})
				}
			}
			for _, q := range v.Spec.Questions {
				e := Entry{Kind: KindQuestion, ID: q.Number, State: "open", Text: q.Text, URL: page + "#" + q.Anchor}
				if q.Closed { // the project page lists only the open ones
					e.State, e.URL = "closed", board.PageURL(p, v, "spec")
					for _, d := range v.Docs {
						if d.Kind == "spec" {
							e.URL += "#" + d.Heading(q.Line)
						}
					}
				}
				add(v, first, e)
			}
			for _, d := range v.Docs {
				u := board.PageURL(p, v, d.Key)
				if a := d.ADR; a != nil {
					add(v, first, Entry{Kind: KindDecision, ID: fmt.Sprintf("%04d", a.Number), State: a.Status, Text: a.Title, URL: u})
				}
				for _, h := range d.Headings {
					if h.Level == 1 && d.ADR != nil {
						continue // the decision itself
					}
					add(v, first, Entry{Kind: KindHeading, Where: d.Title, Text: h.Text, URL: u + "#" + h.Anchor})
				}
			}
		}
		view(base, true)
		for _, v := range p.Worktrees {
			if v != base {
				view(v, false)
			}
		}
	}
	return x
}

func state(done, aside bool, yes, skipped string) string {
	switch {
	case done:
		return yes
	case aside:
		return skipped
	}
	return "to do"
}

// Part is a piece of a result's text, and whether it is what was searched for.
type Part struct {
	Text string
	Hit  bool
}

// Result is an entry that matched, with its text cut around the match.
type Result struct {
	Entry
	Parts []Part
}

// Group is the results of one kind in one project.
type Group struct {
	Kind, Repo, Project string
	Results             []Result
}

// Results is what a search found, best first.
type Results struct {
	Query  string
	Groups []Group
	Shown  int
	Total  int
}

// Find returns the entries that have every word of the query, in their text or in what they belong to: "ledger 2.1"
// is step or criterion 2.1 of ledger. in is the page of the project being read, or "": its entries come before others
// that match as well.
func (x *Index) Find(query, in string) Results {
	words := strings.Fields(strings.ToLower(query))
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	res := Results{Query: strings.TrimSpace(query)}
	if len(words) == 0 {
		return res
	}
	type hit struct{ i, score int }
	var hits []hit
	for i := range x.entries {
		if s := score(&x.entries[i], words); s > 0 {
			if in != "" && x.entries[i].page == in {
				s += nearby
			}
			hits = append(hits, hit{i, s})
		}
	}
	res.Total = len(hits)
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return kindOrder[x.entries[hits[a].i].Kind] < kindOrder[x.entries[hits[b].i].Kind]
	})
	if len(hits) > Most {
		hits = hits[:Most]
	}
	res.Shown = len(hits)
	mark := marker(words)
	at := map[[3]string]int{}
	for _, h := range hits {
		e := x.entries[h.i]
		k := [3]string{e.Kind, e.Repo, e.Project}
		g, ok := at[k]
		if !ok {
			g = len(res.Groups)
			at[k] = g
			res.Groups = append(res.Groups, Group{Kind: e.Kind, Repo: e.Repo, Project: e.Project})
		}
		res.Groups[g].Results = append(res.Groups[g].Results, Result{Entry: e, Parts: parts(e.Text, mark)})
	}
	return res
}

// score is 0 unless every word is there. A word that is the entry's own id counts most, then the project's name, then one that starts a word
// of the text, then one inside a word, then one only in what the entry belongs to.
func score(e *Entry, words []string) int {
	total := 0
	for _, w := range words {
		i := strings.Index(e.text, w)
		switch {
		case w == e.id:
			total += 40
		case e.Kind == KindProject && e.text == w:
			total += 50
		case w == e.project:
			total += 30 // "hub 5.1" is hub's, not another project's step that mentions hub
		case i == 0 || strings.Contains(e.text, " "+w):
			total += 10
		case i > 0:
			total += 6
		case strings.Contains(e.context, w):
			total += 2
		default:
			return 0
		}
	}
	return total
}

func marker(words []string) *regexp.Regexp {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = regexp.QuoteMeta(w)
	}
	sort.Slice(q, func(i, j int) bool { return len(q[i]) > len(q[j]) }) // the longest that fits
	return regexp.MustCompile("(?i)" + strings.Join(q, "|"))
}

// parts cuts a long text around its first match and marks each match.
func parts(text string, mark *regexp.Regexp) []Part {
	before, after := "", ""
	if len(text) > excerpt {
		from := 0
		if m := mark.FindStringIndex(text); m != nil && m[0] > excerpt/2 {
			from = m[0] - excerpt/3
			if sp := strings.IndexByte(text[from:], ' '); sp >= 0 && from+sp < m[0] {
				from += sp + 1
			}
			before = "… "
		}
		to := from + excerpt
		if to < len(text) {
			if sp := strings.LastIndexByte(text[from:to], ' '); sp > 0 {
				to = from + sp
			}
			after = " …"
		} else {
			to = len(text)
		}
		text = strings.ToValidUTF8(text[from:to], "")
	}
	out := []Part{{Text: before}}
	last := 0
	for _, m := range mark.FindAllStringIndex(text, -1) {
		out = append(out, Part{Text: text[last:m[0]]}, Part{Text: text[m[0]:m[1]], Hit: true})
		last = m[1]
	}
	out = append(out, Part{Text: text[last:] + after})
	kept := out[:0]
	for _, p := range out {
		if p.Text != "" {
			kept = append(kept, p)
		}
	}
	return kept
}
