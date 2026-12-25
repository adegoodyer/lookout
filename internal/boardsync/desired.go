// Package boardsync keeps boards in other apps in step with projects, over board-sync/v1 (docs/board-sync.md): it makes
// the board a project should have from its docs, and sends it to the targets in overwatch.yaml. With no target in the
// config none of it runs, and overwatch makes no outbound connection.
package boardsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/graph"
)

// Version is the interface's.
const Version = "board-sync/v1"

// The contract's limits (docs/board-sync.md#limits). Text over them is shortened; a board over them isn't sent.
const (
	maxBody        = 2 << 20
	maxLists       = 100
	maxCards       = 1000
	maxItems       = 5000
	maxTitle       = 200 // a board's or list's title, a link's name
	maxText        = 500 // a card's title, an item's text
	maxDescription = 10000
	maxURL         = 2048
	maxID          = 200
)

// Desired is the whole board a project should have.
type Desired struct {
	Version string  `json:"version"`
	Source  Source  `json:"source"`
	Board   Heading `json:"board"`
	Lists   []*List `json:"lists"`
}

// Source says where the board comes from.
type Source struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Heading is the board's own title.
type Heading struct {
	Title string `json:"title"`
}

// List is one list with its cards in order.
type List struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Cards []Card `json:"cards"`
}

// Card is a step, a question, a proposed decision or a phase's acceptance.
type Card struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Done        bool   `json:"done"`
	DoneOn      string `json:"done_on,omitempty"`
	Description string `json:"description,omitempty"`
	Links       []Link `json:"links,omitempty"`
	Checklist   []Item `json:"checklist,omitempty"`
}

// Link is a named address on a card.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Item is one line of a card's checklist.
type Item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

var badID = regexp.MustCompile(`[^A-Za-z0-9._:/-]+`)

// boardID is a project's id at every target; ok is false for a name an id can't hold. The prefix is Overwatch's first
// name: receivers find a board by its id, so a new prefix would cut every board already made loose.
func boardID(repo, project string) (id string, ok bool) {
	id = "lookout:" + repo + "/" + project
	return id, !badID.MatchString(id) && len(id) <= maxID
}

// ids hands out ids that are never the same twice: a doc can number two steps alike.
type ids map[string]int

func (s ids) next(kind, id string) string {
	id = kind + ":" + strings.Trim(badID.ReplaceAllString(id, "-"), "-")
	id = id[:min(len(id), maxID-8)]
	s[id]++
	if n := s[id]; n > 1 {
		return s.next(kind, strings.TrimPrefix(id, kind+":")+"-again-"+strconv.Itoa(n))
	}
	return id
}

// short cuts text to n characters, ending in "..." when some is missing.
func short(s string, n int) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-3])) + "..."
}

func orUntitled(s string) string {
	if s == "" {
		return "Untitled"
	}
	return s
}

// day is a date the contract accepts, or "".
func day(s string) string {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return ""
	}
	return s
}

// maker makes one project's board.
type maker struct {
	v     *board.View
	page  string // the project's page, or "" when overwatch's own address isn't known
	cards ids
	items ids
}

// link points at a place on the project's page or, when overwatch doesn't know its own address, at the line on GitHub.
func (m *maker) link(name, place, kind string, line int) []Link {
	u := m.v.Link(kind, line)
	if m.page != "" {
		u = m.page + place
	}
	return links(name, u)
}

func links(name, u string) []Link {
	p, err := url.Parse(u)
	if u == "" || err != nil || (p.Scheme != "http" && p.Scheme != "https") || len(u) > maxURL {
		return nil
	}
	return []Link{{Name: short(name, maxTitle), URL: u}}
}

// Make builds the board a project should have, from its main version only: a worktree's changes can still be abandoned.
// self is overwatch's own address, or "". Its errors are for people.
func Make(p *board.Project, self string) (*Desired, error) {
	v := p.Main
	if v == nil {
		return nil, errors.New("this project is only in a worktree, and only the default branch is sent")
	}
	for _, d := range v.Docs {
		// sending what is left would archive every card that comes from the doc
		if d.Problem != "" && d.Kind != "adr" {
			return nil, fmt.Errorf("%s can't be read (%s), so nothing is sent until it can", d.Rel, d.Problem)
		}
	}
	m := &maker{v: v, cards: ids{}, items: ids{}}
	if self != "" {
		m.page = strings.TrimRight(self, "/") + board.PageURL(p, v, "")
	}
	d := &Desired{Version: Version, Source: Source{Name: "overwatch", URL: m.page}, Board: Heading{Title: short(p.Name, maxTitle)}}
	d.Lists = append(d.Lists, m.decisions(), m.questions())
	d.Lists = append(d.Lists, m.phases()...)
	return d, d.fits()
}

func (m *maker) decisions() *List {
	l := &List{ID: "decisions", Title: "Decisions", Cards: []Card{}}
	for _, d := range m.v.Records() {
		if d.ADR.Status != "proposed" {
			continue
		}
		n := fmt.Sprintf("%04d", d.ADR.Number)
		u := m.v.LineURL(d, 1)
		if m.page != "" {
			u = m.page + "/doc/" + d.Key
		}
		l.Cards = append(l.Cards, Card{ID: m.cards.next("adr", n), Title: short(n+" - "+d.ADR.Title, maxText), Links: links("Decision "+n, u)})
	}
	return l
}

func (m *maker) questions() *List {
	l := &List{ID: "questions", Title: "Questions", Cards: []Card{}}
	for _, q := range m.v.Spec.Questions {
		if q.Closed {
			continue
		}
		c := Card{ID: m.cards.next("question", q.Number), Title: orUntitled(short(q.Text, maxText)),
			Links: m.link("Question "+q.Number, "#"+q.Anchor, "spec", q.Line)}
		if c.Title != q.Text {
			c.Description = short(q.Text, maxDescription)
		}
		l.Cards = append(l.Cards, c)
	}
	return l
}

// phases are a list per roadmap phase, each ending in the card with the phase's criteria. Criteria whose section isn't a
// phase - the cross-cutting ones, the nasty cases - go in a list of their own at the end.
func (m *maker) phases() []*List {
	var out []*List
	lists := ids{}
	placed := map[int]bool{}
	for _, ph := range m.v.Roadmap.Phases {
		l := &List{ID: lists.next("phase", ph.ID), Title: orUntitled(short(phaseTitle(ph.ID, ph.Title), maxTitle)), Cards: []Card{}}
		for _, s := range ph.Steps {
			l.Cards = append(l.Cards, m.step(s))
		}
		for i, u := range m.v.UAT.Phases {
			if u.ID == ph.ID && !placed[i] && len(u.Criteria) > 0 {
				placed[i] = true
				l.Cards = append(l.Cards, m.acceptance(u))
			}
		}
		out = append(out, l)
	}
	rest := &List{ID: "acceptance", Title: "Acceptance"}
	for i, u := range m.v.UAT.Phases {
		if !placed[i] && len(u.Criteria) > 0 {
			rest.Cards = append(rest.Cards, m.acceptance(u))
		}
	}
	if len(rest.Cards) > 0 {
		out = append(out, rest)
	}
	return out
}

// phaseTitle is "Phase 1 - Import", or the heading alone when it has no number.
func phaseTitle(id, title string) string {
	id = graph.PhaseID(id)
	switch {
	case id == "":
		return title
	case title == "":
		return "Phase " + id
	}
	return "Phase " + id + " - " + title
}

func (m *maker) step(s docs.Step) Card {
	name := "Roadmap step"
	if s.Label() != "" {
		name += " " + s.Label()
	}
	c := Card{ID: m.cards.next("step", s.ID), Title: orUntitled(short(s.Name, maxText)), Done: !s.Open(),
		Links: m.link(name, "#"+s.Anchor, "roadmap", s.Line)}
	if c.Done {
		c.DoneOn = day(s.Date)
	}
	var says []string
	if s.Text != c.Title {
		says = append(says, s.Text)
	}
	if len(s.Criteria) > 0 {
		says = append(says, "Criteria: "+strings.Join(s.Criteria, ", "))
	}
	c.Description = short(strings.Join(says, "\n\n"), maxDescription)
	return c
}

func (m *maker) acceptance(u docs.UATPhase) Card {
	title := u.Title
	if id := graph.PhaseID(u.ID); id != "" && id[0] >= '0' && id[0] <= '9' {
		title = "Phase " + id
	}
	c := Card{ID: m.cards.next("acceptance", u.ID), Title: orUntitled(short(title+" - acceptance", maxText)), Done: true,
		Links: m.link("Acceptance tests", "#uat-h", "uat", u.Line)}
	for _, x := range u.Criteria {
		done := x.Ticked || x.NA
		c.Checklist = append(c.Checklist, Item{ID: m.items.next("uat", x.ID), Text: orUntitled(short(strings.TrimSpace(x.ID+" "+x.Text), maxText)), Done: done})
		c.Done = c.Done && done
		if d := day(x.Date); d > c.DoneOn {
			c.DoneOn = d
		}
	}
	if !c.Done {
		c.DoneOn = ""
	}
	return c
}

// fits says what a receiver could refuse about the board's size, so the reason names the docs rather than the request.
func (d *Desired) fits() error {
	cards, items := 0, 0
	for _, l := range d.Lists {
		cards += len(l.Cards)
		for _, c := range l.Cards {
			items += len(c.Checklist)
		}
	}
	switch {
	case len(d.Lists) > maxLists:
		return fmt.Errorf("the docs make %d lists and a board can have %d", len(d.Lists), maxLists)
	case cards > maxCards:
		return fmt.Errorf("the docs make %d cards and a board can have %d", cards, maxCards)
	case items > maxItems:
		return fmt.Errorf("the docs make %d checklist items and a board can have %d", items, maxItems)
	}
	return nil
}

func (d *Desired) encode() ([]byte, error) {
	b, err := json.Marshal(d)
	if err == nil && len(b) > maxBody {
		err = errors.New("the docs make a board of over 2 MB, which is more than can be sent")
	}
	return b, err
}
