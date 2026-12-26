package docs

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// Fact is one row of a README's facts table.
type Fact struct{ Name, Value string }

// Readme is what a project's README says about it.
type Readme struct {
	Title      string
	Status     string // one of the vocabulary's statuses, or "" when none was found
	Facts      []Fact
	Unreadable []Unreadable
}

var statusLine = regexp.MustCompile("(?i)^status[*]*:?[*]*\\s*[*`]*([a-z].*)$")

var firstWord = regexp.MustCompile(`(?i)^[a-z-]+`)

// readStatus is the longest of the vocabulary's statuses a text starts with, or its first word when it starts with none.
func readStatus(text string, v repoconfig.Vocabulary) string {
	text = strings.TrimSpace(text)
	best := ""
	for _, st := range v.Statuses {
		if len(st) > len(best) && len(text) >= len(st) && strings.EqualFold(text[:len(st)], st) {
			if next, _ := utf8.DecodeRuneInString(text[len(st):]); len(text) == len(st) || !unicode.IsLetter(next) && next != '-' {
				best = st
			}
		}
	}
	if best == "" {
		best = strings.ToLower(firstWord.FindString(text))
	}
	return best
}

// ParseReadme reads the title, the facts table (Fact | Value) and the status: the facts table's Status row first, a
// "Status:" line otherwise. A status outside the vocabulary is kept out, and noted.
func ParseReadme(src []byte, v repoconfig.Vocabulary) Readme {
	p := parse(src)
	var r Readme
	for _, s := range p.sections {
		if s.Level == 1 {
			r.Title = plain(s.Text)
			break
		}
	}
	statusAt := 0
	for _, t := range p.tables {
		fact, value := t.col(nil, "fact"), t.col(nil, "value")
		if fact < 0 || value < 0 || r.Facts != nil {
			continue
		}
		for _, row := range t.Rows {
			f := Fact{Name: plain(row.cell(fact)), Value: plain(row.cell(value))}
			r.Facts = append(r.Facts, f)
			if strings.EqualFold(f.Name, "status") && r.Status == "" {
				said := f.Value
				if m := codeSpan.FindStringSubmatch(row.cell(value)); m != nil {
					said = m[1]
				}
				r.Status, statusAt = readStatus(said, v), row.Line
				if !contains(v.Statuses, r.Status) && said != f.Value {
					r.Status = strings.ToLower(said) // the whole of what is in backticks, for the note
				}
			}
		}
	}
	if r.Status == "" {
		// a "Status:" line - a paragraph, or a list item ("- status: **live**")
		lines := append(append([]item(nil), p.paragraphs...), p.items...)
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].Line < lines[j].Line })
		for _, l := range lines {
			text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l.Text), "-*"))
			if m := statusLine.FindStringSubmatch(text); m != nil {
				r.Status, statusAt = readStatus(m[1], v), l.Line
				break
			}
		}
	}
	if r.Status == "" {
		front, _ := frontMatter(src)
		if said, line := frontValue(front, "status"); said != "" {
			r.Status, statusAt = readStatus(said, v), line
		}
	}
	if r.Status != "" && !contains(v.Statuses, r.Status) {
		r.Unreadable = append(r.Unreadable, Unreadable{Line: statusAt, Why: "status " + strconv.Quote(r.Status) + " isn't one of " + strings.Join(v.Statuses, ", ")})
		r.Status = ""
	}
	return r
}

// Decision is a row of the spec's decisions table.
type Decision struct {
	Line                  int
	Topic, Choice, Reason string
	ADRs                  []int // the project's decision records its row links to
}

// Question is an open question in the spec.
type Question struct {
	Line   int
	Anchor string // its place on the project page, as for a step and a criterion
	Number string
	Text   string
	Answer string
	Closed bool
}

// Spec is what the specification records.
type Spec struct {
	Decisions  []Decision
	Questions  []Question
	Unreadable []Unreadable
}

// Place is where a specification is and the glob its project's decision records match, both relative to the repo.
type Place struct{ Rel, Records string }

var mdFileLink = regexp.MustCompile(`\]\(([^)\s#]+\.md)`)

// records are the numbers of the project's own decision records a row links to, not another project's.
func (at Place) records(text string) []int {
	var out []int
	for _, m := range mdFileLink.FindAllStringSubmatch(text, -1) {
		to := path.Join(path.Dir(at.Rel), m[1])
		if strings.HasPrefix(m[1], "/") {
			to = strings.TrimPrefix(path.Clean(m[1]), "/")
		}
		if ok, _ := path.Match(at.Records, to); !ok {
			continue
		}
		if n := recordNumber(to); n > 0 {
			out = append(out, n)
		}
	}
	return out
}

// ParseSpec reads the decisions table (Topic | Decision | Why) and the open questions - a table with a Question
// column or a list - under a heading that names them.
func ParseSpec(src []byte, v repoconfig.Vocabulary, at Place) Spec {
	p := parse(src)
	var s Spec
	questions := append([]string{"open questions"}, v.Headings.Questions...)
	for _, t := range p.tables {
		topic, choice, why := t.col(v.Columns.Topic, "topic"), t.col(v.Columns.Decision, "decision"), t.col(v.Columns.Why, "why")
		if topic >= 0 && choice >= 0 {
			for _, row := range t.Rows {
				d := Decision{Line: row.Line, Topic: plain(row.cell(topic)), Choice: plain(row.cell(choice)), Reason: plain(row.cell(why)),
					ADRs: at.records(strings.Join(row.Cells, " "))}
				s.Decisions = append(s.Decisions, d)
			}
			continue
		}
		if !under(t.Under, questions) {
			continue
		}
		q := t.col(v.Columns.Question, "question")
		if q < 0 {
			s.Unreadable = append(s.Unreadable, Unreadable{Line: t.Line, Why: "a table under the open questions with no Question column"})
			continue
		}
		num := t.col(v.Columns.ID, "#")
		for _, row := range t.Rows {
			answer := ""
			if len(t.Header) > q+1 {
				answer = row.cell(q + 1)
			}
			s.Questions = append(s.Questions, question(row.Line, row.cell(num), row.cell(q), answer))
		}
	}
	if len(s.Questions) == 0 {
		for i, it := range p.items {
			if under(it.Under, questions) {
				text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(it.Text), "-*0123456789."))
				if b := boxLine.FindStringSubmatch(it.Text); b != nil { // ticked is answered
					if text = b[2]; b[1] != " " {
						s.Questions = append(s.Questions, question(it.Line, strconv.Itoa(i+1), text, "closed"))
						continue
					}
				}
				s.Questions = append(s.Questions, question(it.Line, strconv.Itoa(i+1), text, ""))
			}
		}
	}
	anchor := anchors("question")
	for i, q := range s.Questions {
		s.Questions[i].Anchor = anchor(q.Number, q.Line)
	}
	return s
}

func question(line int, number, text, answer string) Question {
	lower := strings.ToLower(plain(answer))
	closed := strike.MatchString(text) || strings.HasPrefix(lower, "closed") || strings.HasPrefix(lower, "decided") ||
		strings.Contains(strings.ToLower(text), "~~ decided") || strings.Contains(text, "~~ Decided")
	return Question{Line: line, Number: plain(number), Text: plain(text), Answer: plain(answer), Closed: closed}
}

// Criterion is one acceptance criterion.
type Criterion struct {
	Line      int
	Anchor    string
	ID        string
	Made      bool   // ID isn't in the doc, so nothing shows it: use Label
	Phase     string // its phase's id: 0, 1a, X for cross-cutting, N for the nasty cases
	Text      string
	Ticked    bool
	Date      string
	Automated bool
	NA        bool // annotated as not applicable (N/A, ➖, dropped, superseded), which counts as done
}

// Label is the criterion's number as its doc has it, or "" when it has none.
func (c Criterion) Label() string {
	if c.Made {
		return ""
	}
	return c.ID
}

// UATPhase is a section of criteria.
type UATPhase struct {
	ID, Title string
	Line      int
	Criteria  []Criterion
}

// UAT is the acceptance tests.
type UAT struct {
	Phases     []UATPhase
	Boxes      bool // read from a list of checkboxes, not tables
	Unreadable []Unreadable
}

// Ticked counts the criteria done (ticked or annotated N/A) and all of them.
func (u UAT) Ticked() (done, total int) {
	for _, ph := range u.Phases {
		for _, c := range ph.Criteria {
			total++
			if c.Ticked || c.NA {
				done++
			}
		}
	}
	return
}

// ParseUAT reads every criteria table (a # column and a Criterion or Case column) with the heading it is under. A doc
// with none is read as a list of checkboxes.
func ParseUAT(src []byte, v repoconfig.Vocabulary) UAT {
	p := parse(src)
	var u UAT
	anchor := anchors("criterion")
	byKey := map[string]int{}
	heads := phaseHeadings(v)
	phase := func(under []section) int {
		id, title, line := heads.of(under)
		i, ok := byKey[id+"\x00"+title]
		if !ok {
			u.Phases = append(u.Phases, UATPhase{ID: id, Title: title, Line: line})
			i = len(u.Phases) - 1
			byKey[id+"\x00"+title] = i
		}
		return i
	}
	for _, t := range p.tables {
		num, text := t.col(v.Columns.ID, "#"), t.col(v.Columns.Criterion, "criterion", "case")
		if num < 0 || text < 0 {
			if len(t.Under) > 0 && heads.like(t.Under[len(t.Under)-1].Text) && num >= 0 {
				u.Unreadable = append(u.Unreadable, Unreadable{Line: t.Line, Why: "a table with a # column but no Criterion or Case column - if yours has another name, set vocabulary.columns.criterion"})
			}
			continue
		}
		i := phase(t.Under)
		id := u.Phases[i].ID
		tick := t.col(v.Columns.Done, "✓", "done", "status")
		if tick < 0 {
			tick = 0
		}
		for _, row := range t.Rows {
			tc, txt := row.cell(tick), row.cell(text)
			c := Criterion{Line: row.Line, ID: plain(row.cell(num)), Phase: id, Text: plain(txt),
				Ticked: ticked(tc, v), Date: tickDate(tc, v), Automated: has(txt, v.Automated),
				NA: (notApplicable(tc) && !unticked(tc, v)) || strings.HasPrefix(strings.ToUpper(plain(txt)), "N/A")}
			if c.ID == "" {
				u.Unreadable = append(u.Unreadable, Unreadable{Line: row.Line, Why: "a criterion with no number"})
				continue
			}
			c.Anchor = anchor(c.ID, c.Line)
			u.Phases[i].Criteria = append(u.Phases[i].Criteria, c)
		}
	}
	if len(u.Phases) == 0 {
		for _, b := range p.boxes {
			i := phase(b.Under)
			ph := &u.Phases[i]
			id, text, date := b.read()
			c := Criterion{Line: b.Line, ID: id, Phase: ph.ID, Text: plain(text), Ticked: b.Mark == 'x', Date: date,
				Automated: has(text, v.Automated), NA: b.aside(text)}
			if id == "" {
				c.ID, c.Made = ph.ID+"."+strconv.Itoa(len(ph.Criteria)+1), true
			}
			c.Anchor = anchor(c.ID, c.Line)
			ph.Criteria = append(ph.Criteria, c)
			u.Boxes = true
		}
	}
	u.Unreadable = append(u.Unreadable, strayRows(p, v)...)
	if len(u.Phases) == 0 && len(u.Unreadable) == 0 {
		u.Unreadable = p.nothing("criteria", "a # column and a Criterion column", "criterion")
	}
	return u
}

var (
	boxID     = regexp.MustCompile(`^(\*\*)?([0-9A-Z]+[a-z]?\.[0-9]+)(\*\*)?\s*[-–:.)]?\s+`)
	dateFirst = regexp.MustCompile(`^(?:✅\s*)?(\d{4}-\d{2}-\d{2})\s*[-–:]?\s+`)
	dateLast  = regexp.MustCompile(`\s*(?:✅|[-–(])?\s*(\d{4}-\d{2}-\d{2})\)?\s*$`)
)

// read splits a checkbox's text into the number it starts with, the text itself and, once it is ticked, the date at
// either end of it.
func (b box) read() (id, text, date string) {
	text = strings.TrimSpace(b.Text)
	if b.Mark == 'x' {
		for _, re := range []*regexp.Regexp{dateFirst, dateLast} {
			if m := re.FindStringSubmatchIndex(text); m != nil && m[1]-m[0] < len(text) {
				date = text[m[2]:m[3]]
				text = strings.TrimSpace(text[:m[0]] + text[m[1]:])
				break
			}
		}
	}
	if m := boxID.FindStringSubmatch(text); m != nil {
		id, text = m[2], text[len(m[0]):]
		if m[1] != "" && m[3] == "" { // the number is in bold with the name: **1.2 accounts**
			text = m[1] + text
		}
	}
	return id, text, date
}

// aside is a checkbox set aside rather than ticked: [-], or its whole text struck through.
func (b box) aside(text string) bool {
	return b.Mark == '-' || b.Mark == ' ' && (skipWords.MatchString(plain(text)) || strings.TrimSpace(strike.ReplaceAllString(text, "")) == "")
}

// nothing explains why a doc that isn't empty has none of what it is for.
func (p *parsed) nothing(what, columns, setting string) []Unreadable {
	if strings.TrimSpace(string(p.src)) == "" {
		return nil
	}
	if len(p.tables) == 0 {
		return []Unreadable{{Line: 1, Why: "no " + what + " found: there is no table with " + columns + " and no list of checkboxes (- [ ])"}}
	}
	t := p.tables[0]
	return []Unreadable{{Line: t.Line, Why: "no " + what + " found: this table's columns are " + strings.Join(t.Header, ", ") + ", and one with " + columns +
		" is needed, or a list of checkboxes (- [ ]). If yours has another name, set vocabulary.columns." + setting}}
}

// strayRows reports rows with a tick mark that sit outside a table, usually after a blank line inside one.
func strayRows(p *parsed, v repoconfig.Vocabulary) []Unreadable {
	var out []Unreadable
	for _, s := range p.strays {
		if cells := splitRow(s.Text); len(cells) > 0 && (has(cells[0], v.Done) || has(cells[0], v.Todo)) {
			out = append(out, Unreadable{Line: s.Line, Why: "a row outside its table - a blank line above it ends the table, so it shows as text"})
		}
	}
	return out
}

// unticked is a tick cell that starts with the to-do mark. The first mark decides: "⬜ in git ✅ 2026-10-21 - you: the
// rest" is half done, so it is still to do.
func unticked(cell string, v repoconfig.Vocabulary) bool {
	todo, done := strings.Index(cell, v.Todo), strings.Index(cell, v.Done)
	return todo >= 0 && (done < 0 || todo < done)
}

func ticked(cell string, v repoconfig.Vocabulary) bool {
	return has(cell, v.Done) && !unticked(cell, v)
}

// tickDate is when a row was ticked or set aside - none for one still to do, whose date is about a part of it.
func tickDate(cell string, v repoconfig.Vocabulary) string {
	if unticked(cell, v) {
		return ""
	}
	return isoDate.FindString(cell)
}

var skipWords = regexp.MustCompile(`(?i)^\W*(n/a|dropped|skipped|superseded|withdrawn)\b`)

// notApplicable is a tick cell that sets a row aside rather than ticking it: N/A, ➖, dropped, skipped, superseded.
func notApplicable(cell string) bool {
	return strings.Contains(strings.ToUpper(cell), "N/A") || strings.Contains(cell, "➖") || skipWords.MatchString(plain(cell))
}

// Step is one roadmap step.
type Step struct {
	Line     int
	Anchor   string
	ID       string // its # cell, or the phase's id and its place when the table has none
	Made     bool   // ID isn't in the doc, so nothing shows it: use Label
	Phase    string
	Text     string
	Done     bool
	Skipped  bool // set aside (N/A, ➖, dropped, superseded) - nothing left to do, so it counts as done
	Date     string
	Criteria []string // criterion ids from the UAT column, ranges expanded
	Needs    []string // step refs from the Needs column: 1.3, or <repo>/<project>#<id> across projects
	Notes    []string // Needs entries that aren't refs, kept as written
	Short    string   // Text without the word that marks it as the reader's, when it starts with that
	Name     string   // the start of Short, up to where it goes into detail: the step's title on the map and on a synced card
	Part     string   // what the reader does in it, when the doc says more than the name: the words after the last **you**
	Yours    bool     // marked as the reader's own to do: **you**, or **you - try it**
}

// Open is a step with something left to do.
func (s Step) Open() bool { return !s.Done && !s.Skipped }

// Label is the step's number as its doc has it, or "" when it has none.
func (s Step) Label() string {
	if s.Made {
		return ""
	}
	return s.ID
}

// yours finds the word at the start of something in bold: **you - the deploy key**, or "walk through it - **you**".
func yours(cell string, v repoconfig.Vocabulary) bool {
	return slices.ContainsFunc(boldSpan.FindAllStringSubmatch(cell, -1), func(m []string) bool { return startsYours(m[1], v) })
}

func startsYours(bold string, v repoconfig.Vocabulary) bool {
	word := strings.ToLower(v.Yours)
	if word == "" {
		return false
	}
	rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(bold)), word)
	if !ok {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’'
}

// yourPart is what a cell says after its last mark for the reader: "try it" of "**release** - **you**: try it". The last
// one, because a step that is part done says what is left at its end. A mark that holds the step's name, as in
// "**you - the key**: made", gives only what follows it.
func yourPart(cell, name string, v repoconfig.Vocabulary) string {
	const joins = " -–—:;,."
	marks := boldSpan.FindAllStringSubmatchIndex(cell, -1)
	for _, m := range slices.Backward(marks) {
		bold := cell[m[2]:m[3]]
		if !startsYours(bold, v) {
			continue
		}
		in := strings.Trim(plain(strings.TrimSpace(bold)[len(v.Yours):]), joins)
		after := plain(cell[m[1]:])
		if in == "" || strings.HasPrefix(in, name) {
			return strings.TrimLeft(after, joins)
		}
		return in + after
	}
	return ""
}

// Phase is a roadmap section with steps.
type Phase struct {
	ID, Title string
	Line      int
	DoneWhen  string
	Steps     []Step
}

// Roadmap is the build order.
type Roadmap struct {
	Phases     []Phase
	Boxes      bool // read from a list of checkboxes, not tables
	Unreadable []Unreadable
}

// Progress counts the steps done and all of them.
func (r Roadmap) Progress() (done, total int) {
	for _, ph := range r.Phases {
		for _, s := range ph.Steps {
			total++
			if s.Done || s.Skipped {
				done++
			}
		}
	}
	return
}

var (
	stepRef  = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*#)?[0-9A-Za-z]+\.[0-9]+$`)
	critID   = regexp.MustCompile(`^([0-9A-Za-z]+)\.([0-9]+)$`)
	critSpan = regexp.MustCompile(`^([0-9A-Za-z]+)\.([0-9]+)\s*[-–]\s*(?:([0-9A-Za-z]+)\.)?([0-9]+)$`)
	parens   = regexp.MustCompile(`\([^)]*\)`)
	doneWhen = regexp.MustCompile(`(?i)^done when\b`)
)

// ParseRoadmap reads every step table (a Step column) as a phase named by the headings it sits under. A doc with none is
// read as a list of checkboxes.
func ParseRoadmap(src []byte, v repoconfig.Vocabulary) Roadmap {
	p := parse(src)
	var r Roadmap
	anchor := anchors("step")
	byKey := map[string]int{}
	heads := phaseHeadings(v)
	phase := func(under []section, first int) *Phase {
		id, title, line := heads.of(under)
		key := id + "\x00" + title
		i, ok := byKey[key]
		if !ok {
			ph := Phase{ID: id, Title: title, Line: line}
			for _, para := range p.paragraphs {
				if para.Line > line && para.Line < first && doneWhen.MatchString(strings.TrimSpace(para.Text)) {
					ph.DoneWhen = plain(para.Text)
				}
			}
			r.Phases = append(r.Phases, ph)
			i = len(r.Phases) - 1
			byKey[key] = i
		}
		return &r.Phases[i]
	}
	// add finishes a step from its text and its mark as written, and puts it in its phase
	add := func(ph *Phase, s Step, text, mark string) {
		s.Phase, s.Text = ph.ID, plain(text)
		if s.ID == "" {
			s.ID, s.Made = ph.ID+"."+strconv.Itoa(len(ph.Steps)+1), true
		}
		s.Yours = yours(mark, v) || yours(text, v)
		s.Short = s.Text
		if s.Yours && len(s.Text) > len(v.Yours) && strings.EqualFold(s.Text[:len(v.Yours)], v.Yours) {
			if rest := strings.TrimLeft(s.Text[len(v.Yours):], " -–—:"); rest != "" {
				s.Short = rest
			}
		}
		s.Name = stepName(s.Short, v.Yours)
		if s.Part = yourPart(text, s.Name, v); s.Part == "" {
			s.Part = yourPart(mark, s.Name, v)
		}
		s.Anchor = anchor(s.ID, s.Line)
		ph.Steps = append(ph.Steps, s)
	}
	for _, t := range p.tables {
		text := t.col(v.Columns.Step, "step")
		if text < 0 {
			continue
		}
		ph := phase(t.Under, t.Line)
		num, tick := t.col(v.Columns.ID, "#"), t.col(v.Columns.Done, "✓", "done", "status")
		uat, needs := t.col(v.Columns.UAT, "uat"), t.col(v.Columns.Needs, "needs")
		if tick < 0 {
			tick = 0
		}
		for _, row := range t.Rows {
			mark := row.cell(tick)
			s := Step{Line: row.Line, ID: plain(row.cell(num)), Done: ticked(mark, v), Skipped: notApplicable(mark) && !unticked(mark, v), Date: tickDate(mark, v)}
			if uat >= 0 {
				s.Criteria = criteria(row.cell(uat))
			}
			if needs >= 0 {
				s.Needs, s.Notes = needsOf(row.cell(needs))
			}
			add(ph, s, row.cell(text), mark)
		}
	}
	if len(r.Phases) == 0 {
		for _, b := range p.boxes {
			id, text, date := b.read()
			add(phase(b.Under, b.Line), Step{Line: b.Line, ID: id, Done: b.Mark == 'x', Skipped: b.aside(text), Date: date}, text, "")
			r.Boxes = true
		}
	}
	r.Unreadable = append(r.Unreadable, strayRows(p, v)...)
	if len(r.Phases) == 0 && len(r.Unreadable) == 0 {
		r.Unreadable = p.nothing("steps", "a Step column", "step")
	}
	return r
}

// Current is where the work is, as the index of a phase and of a step in it: the first step left after the one ticked last,
// in the same phase if it has any. A step left behind in an early phase, such as a walkthrough put off, isn't what is being
// worked on. A tick in a section without a number, such as a list of fixes for later, doesn't move it. Without dates to go by it is the first step left, and -1, -1 when none is.
func (r Roadmap) Current() (phase, step int) {
	lastPhase, lastStep, date := -1, -1, ""
	numbered := slices.ContainsFunc(r.Phases, func(ph Phase) bool { return len(ph.ID) <= 4 })
	for i, ph := range r.Phases {
		if numbered && len(ph.ID) > 4 { // made from its heading
			continue
		}
		for j, s := range ph.Steps {
			if s.Done && s.Date != "" && s.Date >= date {
				lastPhase, lastStep, date = i, j, s.Date
			}
		}
	}
	open := func(phase, from int) int {
		for j := from; j < len(r.Phases[phase].Steps); j++ {
			if r.Phases[phase].Steps[j].Open() {
				return j
			}
		}
		return -1
	}
	if lastPhase >= 0 {
		for _, from := range []int{lastStep + 1, 0} {
			if j := open(lastPhase, from); j >= 0 {
				return lastPhase, j
			}
		}
	}
	for _, from := range []int{lastPhase + 1, 0} {
		for i := from; i < len(r.Phases); i++ {
			if j := open(i, 0); j >= 0 {
				return i, j
			}
		}
	}
	return -1, -1
}

// stepName is the start of a step's text, up to where it goes into detail: "watcher" of "watcher: fsnotify on every
// doc". A part that is the reader's own can come second - "release v1 and you - try it" - and isn't part of the name.
func stepName(text, yours string) string {
	end := len(text)
	for _, sep := range []string{": ", " - ", "; ", " (", ". "} {
		if i := strings.Index(text, sep); i >= 3 && i < end {
			end = i
		}
	}
	name := text[:end]
	if tail := " and " + yours; yours != "" && len(name) > len(tail) && strings.EqualFold(name[len(name)-len(tail):], tail) {
		name = name[:len(name)-len(tail)]
	}
	return name
}

// criteria expands a UAT cell: "0.7, 1.5 - 1.9, X.1 (the app's half)" -> 0.7 1.5 1.6 1.7 1.8 1.9 X.1.
func criteria(cell string) []string {
	var out []string
	for _, part := range strings.Split(parens.ReplaceAllString(plain(cell), ""), ",") {
		part = strings.TrimSpace(part)
		if m := critSpan.FindStringSubmatch(part); m != nil && (m[3] == "" || m[3] == m[1]) {
			from, _ := strconv.Atoi(m[2])
			to, _ := strconv.Atoi(m[4])
			if to >= from && to-from < 200 {
				for n := from; n <= to; n++ {
					out = append(out, m[1]+"."+strconv.Itoa(n))
				}
				continue
			}
		}
		if f := strings.Fields(part); len(f) > 0 && critID.MatchString(f[0]) {
			out = append(out, f[0])
		}
	}
	return out
}

func needsOf(cell string) (refs, notes []string) {
	for _, part := range strings.Split(plain(cell), ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "" || part == "-":
		case stepRef.MatchString(part):
			refs = append(refs, part)
		default:
			notes = append(notes, part)
		}
	}
	return
}

// ADR is a decision record.
type ADR struct {
	Number     int
	Title      string
	Status     string // one of ADRStatuses - or "" when the line is missing or unknown
	StatusLine int    // 0 when there is no status
	Date       string
	Supersedes []int
	Unreadable []Unreadable
}

// ADRStatuses are the states a decision record can be in.
var ADRStatuses = []string{"proposed", "accepted", "superseded", "withdrawn", "rejected", "deprecated"}

// Settled says a record's decision no longer stands, so nothing needs to point at it.
func (a ADR) Settled() bool {
	return a.Status != "" && a.Status != "proposed" && a.Status != "accepted"
}

var (
	adrFile    = regexp.MustCompile(`(?i)^(?:adr[-_ ]?)?(\d{1,6})(?:[-_. ]|$)`)
	adrDated   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	adrTitle   = regexp.MustCompile(`^(?i:adr[-_ ]*)?(?:\d{4}\s*[-–:]\s*|\d+\s*[-–:.]\s+)`)
	statusLn   = regexp.MustCompile(`(?i)^(?:[-*]\s*)?\*{0,2}status\*{0,2}:\*{0,2}\s*(.+)$`)
	dateLn     = regexp.MustCompile(`(?i)^(?:[-*]\s*)?\*{0,2}date\*{0,2}:\*{0,2}\s*(.+)$`)
	supersedes = regexp.MustCompile(`(?i)^(?:[-*]\s*)?\*{0,2}supersedes\*{0,2}:`)
	adrNumber  = regexp.MustCompile(`\b(\d{4})\b`)
	anyNumber  = regexp.MustCompile(`\b(\d{1,6})\b`)
)

// recordNumber is the number a decision record's file name starts with: 0002-imports.md, 2-imports.md or
// adr-002-imports.md. 0 is a file that isn't a record: an index, a template or one named by a date.
func recordNumber(name string) int {
	base := strings.TrimSuffix(path.Base(name), ".md")
	if m := adrFile.FindStringSubmatch(base); m != nil && !adrDated.MatchString(base) {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// ParseADR reads a decision record: its number from the file name, the title from its first heading, its status and what
// it supersedes. The status is a "Status:" line, a field of the front matter or the text under a Status heading.
func ParseADR(name string, src []byte) ADR {
	p := parse(src)
	front, _ := frontMatter(src)
	a := ADR{Number: recordNumber(name)}
	for _, s := range p.sections {
		if s.Level == 1 {
			a.Title = adrTitle.ReplaceAllString(plain(s.Text), "")
			break
		}
	}
	if a.Title == "" {
		a.Title, _ = frontValue(front, "title")
	}
	lines := append([]item(nil), p.items...)
	for _, l := range p.lines {
		if n := len(l.Under); n == 0 || n == 1 && l.Under[0].Level == 1 { // above the first section
			lines = append(lines, l)
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Line < lines[j].Line })
	date := ""
	for _, it := range lines {
		line := strings.TrimSpace(it.Text)
		if m := statusLn.FindStringSubmatch(line); m != nil && a.StatusLine == 0 {
			a.status(m[1], it.Line)
		}
		if m := dateLn.FindStringSubmatch(line); m != nil && date == "" {
			date = isoDate.FindString(m[1])
		}
		if supersedes.MatchString(line) {
			numbers := adrNumber.FindAllStringSubmatch(line, -1)
			if numbers == nil {
				numbers = anyNumber.FindAllStringSubmatch(line, -1)
			}
			for _, m := range numbers {
				n, _ := strconv.Atoi(m[1])
				if n != a.Number && !containsInt(a.Supersedes, n) {
					a.Supersedes = append(a.Supersedes, n)
				}
			}
		}
	}
	if said, line := frontValue(front, "status"); a.StatusLine == 0 && said != "" {
		a.status(said, line)
	}
	if a.StatusLine == 0 { // the first line under a Status heading
		all := append(append([]item(nil), p.items...), p.lines...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].Line < all[j].Line })
		for _, it := range all {
			if n := len(it.Under); n > 0 && strings.EqualFold(plain(it.Under[n-1].Text), "status") {
				a.status(strings.TrimLeft(strings.TrimSpace(it.Text), "-* "), it.Line)
				break
			}
		}
	}
	if said, _ := frontValue(front, "date"); a.Date == "" {
		if a.Date = isoDate.FindString(said); a.Date == "" {
			a.Date = date
		}
	}
	return a
}

func (a *ADR) status(said string, line int) {
	a.StatusLine = line
	word := strings.ToLower(firstWord.FindString(plain(said)))
	if word == "superceded" { // as adr-tools spells it
		word = "superseded"
	}
	if contains(ADRStatuses, word) {
		a.Status, a.Date = word, isoDate.FindString(said)
		return
	}
	a.Unreadable = append(a.Unreadable, Unreadable{Line: line, ADRStatus: true, Why: "a status that isn't " + ADRStatusList()})
}

// ADRStatusList is the statuses as a sentence has them.
func ADRStatusList() string {
	n := len(ADRStatuses) - 1
	return strings.Join(ADRStatuses[:n], ", ") + " or " + ADRStatuses[n]
}

// phaseNames finds the headings that name a phase or another section of steps or criteria.
type phaseNames struct{ numbered *regexp.Regexp }

func phaseHeadings(v repoconfig.Vocabulary) phaseNames {
	if len(v.Headings.Phase) == 0 {
		return phaseNames{builtInPhase}
	}
	words := []string{"Phase", "Step", "Part"}
	for _, w := range v.Headings.Phase {
		words = append(words, regexp.QuoteMeta(strings.TrimSpace(w)))
	}
	return phaseNames{phasePattern(words)}
}

var builtInPhase = phasePattern([]string{"Phase", "Step", "Part"})

func phasePattern(words []string) *regexp.Regexp {
	return regexp.MustCompile(`^(?:(?:` + strings.Join(words, "|") + `)\s+)?([0-9]+[a-z]?|[A-Z])\s*[-–:]\s*(.+)$`)
}

func (p phaseNames) like(h string) bool { return p.numbered.MatchString(h) || specialPhase(h) != "" }

func specialPhase(h string) string {
	switch strings.ToLower(strings.TrimSpace(h)) {
	case "design":
		return "D"
	case "cross-cutting", "cross cutting":
		return "X"
	case "the nasty cases", "nasty cases":
		return "N"
	}
	return ""
}

// of names the phase a table sits under, from the nearest heading that looks like one (Phase 1a - Boards,
// 0 - Skeleton, Design, Cross-Cutting) or, failing that, the nearest heading of all - with sub-headings joined on.
func (p phaseNames) of(under []section) (id, title string, line int) {
	for i := len(under) - 1; i >= 0; i-- {
		h := plain(under[i].Text)
		if m := p.numbered.FindStringSubmatch(h); m != nil {
			return m[1], m[2], under[i].Line
		}
		if sp := specialPhase(h); sp != "" {
			return sp, h, under[i].Line
		}
	}
	if len(under) == 0 {
		return "-", "", 0
	}
	// the outermost section below the title names it; deeper headings (### Fixes) add to its title
	start := 0
	if under[0].Level == 1 && len(under) > 1 {
		start = 1
	}
	parts := []string{}
	for _, s := range under[start:] {
		parts = append(parts, plain(s.Text))
	}
	title = strings.Join(parts, " - ")
	return slug(title), title, under[len(under)-1].Line
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func under(sections []section, names []string) bool {
	for _, s := range sections {
		if h := strings.ToLower(plain(s.Text)); slices.ContainsFunc(names, func(n string) bool { return strings.Contains(h, n) }) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func containsInt(list []int, n int) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}
