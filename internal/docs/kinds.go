package docs

import (
	"path"
	"regexp"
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

var statusLine = regexp.MustCompile(`(?i)^status:?\s*\**([a-z-]+)`)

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
		fact, value := t.col("fact"), t.col("value")
		if fact < 0 || value < 0 || r.Facts != nil {
			continue
		}
		for _, row := range t.Rows {
			f := Fact{Name: plain(row.cell(fact)), Value: plain(row.cell(value))}
			r.Facts = append(r.Facts, f)
			if strings.EqualFold(f.Name, "status") && r.Status == "" {
				if m := codeSpan.FindStringSubmatch(row.cell(value)); m != nil {
					r.Status, statusAt = strings.ToLower(m[1]), row.Line
				} else if w := strings.Fields(f.Value); len(w) > 0 {
					r.Status, statusAt = strings.ToLower(w[0]), row.Line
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
				r.Status, statusAt = strings.ToLower(m[1]), l.Line
				break
			}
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

// adrLink is a link to one of the project's own decision records, not another project's.
var adrLink = regexp.MustCompile(`\]\((?:\./)?adr/(\d{4})-[^)\s]*\.md`)

// ParseSpec reads the decisions table (Topic | Decision | Why) and the open questions - a table with a Question
// column or a list - under a heading that names them.
func ParseSpec(src []byte) Spec {
	p := parse(src)
	var s Spec
	for _, t := range p.tables {
		topic, choice, why := t.col("topic"), t.col("decision"), t.col("why")
		if topic >= 0 && choice >= 0 {
			for _, row := range t.Rows {
				d := Decision{Line: row.Line, Topic: plain(row.cell(topic)), Choice: plain(row.cell(choice)), Reason: plain(row.cell(why))}
				for _, m := range adrLink.FindAllStringSubmatch(strings.Join(row.Cells, " "), -1) {
					n, _ := strconv.Atoi(m[1])
					d.ADRs = append(d.ADRs, n)
				}
				s.Decisions = append(s.Decisions, d)
			}
			continue
		}
		if !under(t.Under, "open questions") {
			continue
		}
		q := t.col("question")
		if q < 0 {
			s.Unreadable = append(s.Unreadable, Unreadable{Line: t.Line, Why: "a table under Open Questions with no Question column"})
			continue
		}
		num := t.col("#")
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
			if under(it.Under, "open questions") {
				text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(it.Text), "-*0123456789."))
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
	Phase     string // its phase's id: 0, 1a, X for cross-cutting, N for the nasty cases
	Text      string
	Ticked    bool
	Date      string
	Automated bool
	NA        bool // annotated as not applicable (N/A, ➖, dropped, superseded), which counts as done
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

// ParseUAT reads every criteria table (a # column and a Criterion or Case column) with the heading it is under.
func ParseUAT(src []byte, v repoconfig.Vocabulary) UAT {
	p := parse(src)
	var u UAT
	anchor := anchors("criterion")
	byKey := map[string]int{}
	for _, t := range p.tables {
		num, text := t.col("#"), t.col("criterion", "case")
		if num < 0 || text < 0 {
			if len(t.Under) > 0 && phaseLike(t.Under[len(t.Under)-1].Text) && t.col("#") >= 0 {
				u.Unreadable = append(u.Unreadable, Unreadable{Line: t.Line, Why: "a table with a # column but no Criterion or Case column"})
			}
			continue
		}
		id, title, line := phaseOf(t.Under)
		i, ok := byKey[id+"\x00"+title]
		if !ok {
			u.Phases = append(u.Phases, UATPhase{ID: id, Title: title, Line: line})
			i = len(u.Phases) - 1
			byKey[id+"\x00"+title] = i
		}
		tick := t.col("✓", "done", "status")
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
	u.Unreadable = append(u.Unreadable, strayRows(p, v)...)
	return u
}

// strayRows reports rows with a tick mark that sit outside a table, usually after a blank line inside one.
func strayRows(p *parsed, v repoconfig.Vocabulary) []Unreadable {
	var out []Unreadable
	for _, s := range p.strays {
		if cells := splitRow(s.Text); len(cells) > 0 && (has(cells[0], v.Done) || has(cells[0], v.Todo)) {
			out = append(out, Unreadable{Line: s.Line, Why: "a row outside its table - a blank line above it ends the table, so GitHub shows it as text"})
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
	word := strings.ToLower(v.Yours)
	if word == "" {
		return false
	}
	for _, m := range boldSpan.FindAllStringSubmatch(cell, -1) {
		rest, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(m[1])), word)
		if !ok {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(rest); rest == "" || !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’' {
			return true
		}
	}
	return false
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

// ParseRoadmap reads every step table (a Step column) as a phase named by the headings it sits under.
func ParseRoadmap(src []byte, v repoconfig.Vocabulary) Roadmap {
	p := parse(src)
	var r Roadmap
	anchor := anchors("step")
	byKey := map[string]int{}
	for _, t := range p.tables {
		text := t.col("step")
		if text < 0 {
			continue
		}
		id, title, line := phaseOf(t.Under)
		key := id + "\x00" + title
		i, ok := byKey[key]
		if !ok {
			ph := Phase{ID: id, Title: title, Line: line}
			for _, para := range p.paragraphs {
				if para.Line > line && para.Line < t.Line && doneWhen.MatchString(strings.TrimSpace(para.Text)) {
					ph.DoneWhen = plain(para.Text)
				}
			}
			r.Phases = append(r.Phases, ph)
			i = len(r.Phases) - 1
			byKey[key] = i
		}
		num, tick, uat, needs := t.col("#"), t.col("✓", "done", "status"), t.col("uat"), t.col("needs")
		if tick < 0 {
			tick = 0
		}
		for _, row := range t.Rows {
			s := Step{Line: row.Line, Phase: id, Text: plain(row.cell(text)), Done: ticked(row.cell(tick), v),
				Skipped: notApplicable(row.cell(tick)) && !unticked(row.cell(tick), v), Date: tickDate(row.cell(tick), v)}
			s.ID = plain(row.cell(num))
			if num < 0 || s.ID == "" {
				s.ID, s.Made = id+"."+strconv.Itoa(len(r.Phases[i].Steps)+1), true
			}
			if uat >= 0 {
				s.Criteria = criteria(row.cell(uat))
			}
			if needs >= 0 {
				s.Needs, s.Notes = needsOf(row.cell(needs))
			}
			s.Yours = yours(row.cell(tick), v) || yours(row.cell(text), v)
			s.Short = s.Text
			if s.Yours && len(s.Text) > len(v.Yours) && strings.EqualFold(s.Text[:len(v.Yours)], v.Yours) {
				if rest := strings.TrimLeft(s.Text[len(v.Yours):], " -–—:"); rest != "" {
					s.Short = rest
				}
			}
			s.Name = stepName(s.Short, v.Yours)
			s.Anchor = anchor(s.ID, s.Line)
			r.Phases[i].Steps = append(r.Phases[i].Steps, s)
		}
	}
	r.Unreadable = append(r.Unreadable, strayRows(p, v)...)
	return r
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
	Status     string // proposed, accepted, superseded, withdrawn - or "" when the line is missing or unknown
	StatusLine int    // 0 when there is no Status line
	Date       string
	Supersedes []int
	Unreadable []Unreadable
}

var (
	adrFile    = regexp.MustCompile(`^(\d{4})-`)
	adrTitle   = regexp.MustCompile(`^\d{4}\s*[-–:]\s*`)
	statusLn   = regexp.MustCompile(`(?i)^[-*]\s*status:\s*(.+)$`)
	supersedes = regexp.MustCompile(`(?i)^[-*]\s*supersedes:`)
	adrNumber  = regexp.MustCompile(`\b(\d{4})\b`)
	adrStatus  = []string{"proposed", "accepted", "superseded", "withdrawn"}
)

// ParseADR reads a decision record: its number from the file name, the title from its first heading and the Status
// and Supersedes lines.
func ParseADR(name string, src []byte) ADR {
	p := parse(src)
	var a ADR
	if m := adrFile.FindStringSubmatch(path.Base(name)); m != nil {
		a.Number, _ = strconv.Atoi(m[1])
	}
	for _, s := range p.sections {
		if s.Level == 1 {
			a.Title = adrTitle.ReplaceAllString(plain(s.Text), "")
			break
		}
	}
	for _, it := range p.items {
		line := strings.TrimSpace(it.Text)
		if m := statusLn.FindStringSubmatch(line); m != nil && a.StatusLine == 0 {
			a.StatusLine = it.Line
			words := strings.Fields(strings.ToLower(plain(m[1])))
			if len(words) > 0 && contains(adrStatus, words[0]) {
				a.Status, a.Date = words[0], isoDate.FindString(m[1])
			} else {
				a.Unreadable = append(a.Unreadable, Unreadable{Line: it.Line, ADRStatus: true, Why: "a Status line that isn't proposed, accepted, superseded or withdrawn"})
			}
		}
		if supersedes.MatchString(line) {
			for _, m := range adrNumber.FindAllStringSubmatch(line, -1) {
				n, _ := strconv.Atoi(m[1])
				if n != a.Number && !containsInt(a.Supersedes, n) {
					a.Supersedes = append(a.Supersedes, n)
				}
			}
		}
	}
	return a
}

// phaseLike is a heading that names a phase or another section of steps or criteria.
func phaseLike(h string) bool { return phaseHeading.MatchString(h) || specialPhase(h) != "" }

var phaseHeading = regexp.MustCompile(`^(?:(?:Phase|Step|Part)\s+)?([0-9]+[a-z]?|[A-Z])\s*[-–:]\s*(.+)$`)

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

// phaseOf names the phase a table sits under, from the nearest heading that looks like one (Phase 1a - Boards,
// 0 - Skeleton, Design, Cross-Cutting) or, failing that, the nearest heading of all - with sub-headings joined on.
func phaseOf(under []section) (id, title string, line int) {
	for i := len(under) - 1; i >= 0; i-- {
		h := plain(under[i].Text)
		if m := phaseHeading.FindStringSubmatch(h); m != nil {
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

func under(sections []section, name string) bool {
	for _, s := range sections {
		if strings.Contains(strings.ToLower(plain(s.Text)), name) {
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
