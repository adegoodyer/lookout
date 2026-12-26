package board

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/repos"
)

// Event is one change worth telling, in the words of the docs: "step 1.4 done", never "a file was written".
type Event struct {
	ID       uint64
	Time     time.Time
	Kind     string // step-done, criterion-ticked, adr-status, question-closed, status, doc-changed, project-added, worktree-opened, worktree-removed, commit
	Repo     string
	Project  string // empty for a worktree's own events
	Checkout string // MainCheckout or the worktree's name
	Text     string
	URL      string // where to see it; empty when it is gone

	Doc string // for doc-changed: which doc, so a run of saves stays one event
}

// MaxEvents is how many the feed holds when it lives only in memory.
const MaxEvents = 500

// sameEdit is how long after a doc's last change another belongs to the same piece of editing.
const sameEdit = 5 * time.Minute

// addEvents puts new events in front of the feed, newest first. A doc that keeps changing moves its event up rather
// than adding one per save (UAT 2.3).
func addEvents(feed, fresh []Event, id *uint64, most int) []Event {
	out := append([]Event(nil), feed...)
	for _, e := range fresh {
		if e.Kind == "doc-changed" {
			for i, old := range out {
				if old.Kind == e.Kind && old.Doc == e.Doc && old.Checkout == e.Checkout && old.Repo == e.Repo && e.Time.Sub(old.Time) < sameEdit {
					out = append(out[:i:i], out[i+1:]...)
					break
				}
			}
		}
		*id++
		e.ID = *id
		out = append([]Event{e}, out...)
	}
	return out[:min(len(out), most)]
}

// changes compares two boards and says what happened between them.
func (bl *Builder) changes(old, cur *Board) []Event {
	var out []Event
	now := cur.Built
	was, is := checkouts(old), checkouts(cur)
	for _, c := range cur.Checkouts {
		if c.Kind != repos.Worktree {
			continue
		}
		before, ok := was[c.Repo+"\x00"+c.Name]
		switch {
		case !ok:
			out = append(out, Event{Time: now, Kind: "worktree-opened", Repo: c.Repo, Checkout: c.Name, Text: "worktree opened" + onBranch(c), URL: "/worktrees"})
		case before.Head != c.Head && c.Head != "":
			out = append(out, Event{Time: now, Kind: "commit", Repo: c.Repo, Checkout: c.Name, Text: "commit " + c.Head + ": " + c.Subject, URL: "/worktrees"})
		}
	}
	for _, c := range old.Checkouts {
		if _, ok := is[c.Repo+"\x00"+c.Name]; !ok && c.Kind == repos.Worktree {
			out = append(out, Event{Time: now, Kind: "worktree-removed", Repo: c.Repo, Checkout: c.Name, Text: "worktree removed" + onBranch(c)})
		}
	}
	for _, p := range cur.Projects {
		op := old.Project(p.Repo, p.Name)
		if op == nil {
			v := p.Default()
			out = append(out, Event{Time: now, Kind: "project-added", Repo: p.Repo, Project: p.Name, Checkout: v.Checkout, Text: "project added", URL: PageURL(p, v, "")})
			continue
		}
		if p.Main != nil && op.Main != nil {
			out = append(out, bl.viewChanges(p, op.Main, p.Main, now)...)
		}
		for _, v := range p.Worktrees {
			if _, ok := was[p.Repo+"\x00"+v.Checkout]; !ok {
				continue // the worktree itself is the news
			}
			ov := op.Version(v.Checkout)
			if ov != nil && ov.Checkout != v.Checkout {
				ov = nil
			}
			out = append(out, bl.viewChanges(p, ov, v, now)...)
		}
	}
	return out
}

func checkouts(b *Board) map[string]*repos.Checkout {
	m := map[string]*repos.Checkout{}
	for _, c := range b.Checkouts {
		m[c.Repo+"\x00"+c.Name] = c
	}
	return m
}

func onBranch(c *repos.Checkout) string {
	if c.Branch == "" {
		return ""
	}
	return " on " + c.Branch
}

// PageURL is a project's page, or one of its docs, in a version.
func PageURL(p *Project, v *View, doc string) string {
	u := "/p/" + url.PathEscape(p.Repo) + "/" + url.PathEscape(p.Name)
	if doc != "" {
		u += "/doc/" + doc
	}
	if v.Worktree {
		u += "?v=" + url.QueryEscape(v.Checkout)
	}
	return u
}

// stepName is "step 1.4", or "a step" when its table has no numbers.
func stepName(s docs.Step) string {
	if n := s.Label(); n != "" {
		return "step " + n
	}
	return "a step"
}

// viewChanges compares a version's docs with the last build's. A worktree's doc that hadn't changed until now is
// compared with where its branch left the default branch, which is what it was.
func (bl *Builder) viewChanges(p *Project, old, v *View, now time.Time) []Event {
	var out []Event
	for _, d := range v.Docs {
		if d.read == nil || (v.Worktree && !d.Changed) {
			continue
		}
		var before *built
		if old != nil {
			if od := old.Doc(d.Key); od != nil && (od.Changed || !v.Worktree) {
				if od.sum == d.sum || od.read == nil {
					continue
				}
				before = od.read
			}
		}
		if before == nil && v.Worktree && d.Base != nil {
			before = bl.parse(repos.Doc{Kind: d.Kind, Rel: d.Rel}, d.Base)
		}
		e := Event{Time: now, Repo: p.Repo, Project: p.Name, Checkout: v.Checkout, URL: PageURL(p, v, d.Key)}
		var said []Event
		say := func(kind, format string, args ...any) {
			x := e
			x.Kind, x.Text = kind, fmt.Sprintf(format, args...)
			said = append(said, x)
		}
		if before == nil {
			say("doc-changed", "%s added", d.Title)
		} else {
			docChanges(d.Kind, before, d.read, say)
			if len(said) == 0 {
				say("doc-changed", "%s changed", d.Title)
			}
		}
		for i := range said {
			said[i].Doc = d.Rel
		}
		out = append(out, said...)
	}
	return out
}

// docChanges says what changed inside one doc.
func docChanges(kind string, a, b *built, say func(kind, format string, args ...any)) {
	switch kind {
	case "readme":
		if a.readme.Status != b.readme.Status && b.readme.Status != "" {
			say("status", "status is now %s", b.readme.Status)
		}
	case "roadmap":
		was := map[string]docs.Step{}
		for _, ph := range a.roadmap.Phases {
			for _, s := range ph.Steps {
				was[sameAs(s.Label(), s.Text)] = s
			}
		}
		for _, ph := range b.roadmap.Phases {
			for _, s := range ph.Steps {
				o, ok := was[sameAs(s.Label(), s.Text)]
				switch done, before := s.Done || s.Skipped, ok && (o.Done || o.Skipped); {
				case s.Skipped && !before:
					say("step-done", "%s set aside: %s", stepName(s), short(s.Text))
				case done && !before:
					say("step-done", "%s done: %s", stepName(s), short(s.Text))
				case !done && before:
					say("step-done", "%s reopened: %s", stepName(s), short(s.Text))
				}
			}
		}
	case "uat":
		was := map[string]docs.Criterion{}
		for _, ph := range a.uat.Phases {
			for _, c := range ph.Criteria {
				was[sameAs(c.Label(), c.Text)] = c
			}
		}
		for _, ph := range b.uat.Phases {
			for _, c := range ph.Criteria {
				o, ok := was[sameAs(c.Label(), c.Text)]
				switch done, before := c.Ticked || c.NA, ok && (o.Ticked || o.NA); {
				case done && !before:
					say("criterion-ticked", "%s ticked: %s", criterionName(c), short(c.Text))
				case !done && before:
					say("criterion-ticked", "%s unticked: %s", criterionName(c), short(c.Text))
				}
			}
		}
	case "adr":
		if a.adr.Status != b.adr.Status && b.adr.Status != "" {
			say("adr-status", "decision %04d %s: %s", b.adr.Number, b.adr.Status, short(b.adr.Title))
		}
	case "spec":
		was := map[string]bool{}
		for _, q := range a.spec.Questions {
			was[q.Number] = q.Closed
		}
		for _, q := range b.spec.Questions {
			if closed, ok := was[q.Number]; ok && q.Closed && !closed {
				say("question-closed", "question %s closed: %s", q.Number, short(q.Text))
			} else if !ok && !q.Closed {
				say("question-closed", "question %s asked: %s", q.Number, short(q.Text))
			}
		}
	}
}

// short is the start of a text, cut at a word.
func short(s string) string {
	const most = 90
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	cut := string(r[:most])
	if i := strings.LastIndexByte(cut, ' '); i > most/2 {
		cut = cut[:i]
	}
	return string(bytes.TrimRight([]byte(cut), " ,.;:-")) + "..."
}

// sameAs is what tells a step or criterion from the others in both versions of a doc: its number or, without one, its
// text, as a place in the list changes when a line is added above it.
func sameAs(label, text string) string {
	if label != "" {
		return label
	}
	return "\x00" + text
}

func criterionName(c docs.Criterion) string {
	if n := c.Label(); n != "" {
		return "criterion " + n
	}
	return "criterion"
}
