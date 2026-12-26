// Package checks finds where a project's docs have drifted from their layout or from each other: a decision nothing
// links, a step that names a criterion there isn't. A finding never hides anything - the page still shows all it read.
package checks

import (
	"fmt"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// The severities. There is no "error": overwatch shows a project whatever its docs look like.
const (
	Warning = "warning"
	Info    = "info"
)

// Rule is one check. Its name is what overwatch.yaml's checks section uses.
type Rule struct {
	Name, Title, Severity string
}

// Rules is every check with its default severity, in the order the project page shows them.
var Rules = []Rule{
	{"unreadable", "Couldn't be read", Warning},
	{"docs-for-status", "Docs missing for the status", Warning},
	{"status-behind", "Status behind the roadmap", Warning},
	{"adr-in-decisions", "Decision records and the decisions table", Warning},
	{"adr-status", "Decision record statuses", Warning},
	{"duplicate-ids", "Numbers used twice", Warning},
	{"uat-refs", "Steps naming criteria that don't exist", Warning},
	{"needs-refs", "Steps needing steps that don't exist", Warning},
	{"internal-links", "Links to nothing", Warning},
	{"design-gate-questions", "Questions still open", Info},
	{"live-uat-ticked", "Live with criteria unticked", Info},
	{"step-date", "Ticks with no date", Info},
}

// Finding is one thing to look at, and where.
type Finding struct {
	Rule     string
	Severity string
	Key      string // the doc's tab; "" when the finding is about a doc that isn't there
	Doc      string // its title
	Kind     string
	Line     int
	Text     string
}

// Doc is a doc as the checks need it.
type Doc struct {
	Key, Kind, Title, Rel string
	Unreadable            []docs.Unreadable
	Links                 []docs.Link
	ADR                   *docs.ADR
}

// Project is one version of a project.
type Project struct {
	Dir     string // repo-relative, "" at the repo's root
	Layout  repoconfig.Docs
	Readme  docs.Readme
	Spec    docs.Spec
	UAT     docs.UAT
	Roadmap docs.Roadmap
	Docs    []Doc

	// Target says whether a repo-relative path is there, and the anchors a markdown file has (nil when it can't say).
	Target func(rel string) (there bool, anchors map[string]bool)
	// Step says whether another project has a step, for a Needs entry written repo/project#id.
	Step func(repo, project, id string) bool
}

type run struct {
	p        Project
	statuses []string
	stages   repoconfig.Stages
	out      []Finding
}

// Run checks a project, with the config's choice of rules and severities.
func Run(p Project, v repoconfig.Vocabulary, c repoconfig.Checks) []Finding {
	r := &run{p: p, statuses: v.Statuses, stages: v.Stages}
	r.unreadable()
	r.docsForStatus()
	r.statusBehind()
	r.decisions()
	r.adrStatus()
	r.duplicates()
	r.refs()
	r.links()
	r.questions()
	r.liveUAT()
	r.dates()

	severity, order := map[string]string{}, map[string]int{}
	for i, rule := range Rules {
		severity[rule.Name], order[rule.Name] = rule.Severity, i
	}
	for name, s := range c.Severity {
		severity[name] = s
	}
	for _, name := range c.Disable {
		delete(severity, name)
	}
	kept := r.out[:0]
	for _, f := range r.out {
		if s, on := severity[f.Rule]; on {
			f.Severity = s
			kept = append(kept, f)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if a.Severity != b.Severity {
			return a.Severity == Warning
		}
		return order[a.Rule] < order[b.Rule]
	})
	return kept
}

func (r *run) add(rule string, d *Doc, line int, format string, args ...any) {
	f := Finding{Rule: rule, Line: line, Text: fmt.Sprintf(format, args...)}
	if d != nil {
		f.Key, f.Doc, f.Kind = d.Key, d.Title, d.Kind
	}
	r.out = append(r.out, f)
}

func (r *run) doc(kind string) *Doc {
	for i := range r.p.Docs {
		if r.p.Docs[i].Kind == kind {
			return &r.p.Docs[i]
		}
	}
	return nil
}

// reached is whether the project's status is at or past one, in the vocabulary's order. A project with no status, or
// one that is retired, has reached none, and so has any for a stage the config's statuses don't have: nobody is going to finish its docs.
func (r *run) reached(status string) bool {
	at, want := -1, -1
	for i, s := range r.statuses {
		if s == r.p.Readme.Status {
			at = i
		}
		if s == status {
			want = i
		}
	}
	return status != "" && at >= 0 && want >= 0 && at >= want && r.p.Readme.Status != r.stages.Retired
}

func (r *run) past(status string) bool { return r.reached(status) && r.p.Readme.Status != status }

func (r *run) unreadable() {
	for i := range r.p.Docs {
		d := &r.p.Docs[i]
		for _, u := range d.Unreadable {
			if !u.ADRStatus {
				r.add("unreadable", d, u.Line, "%s", u.Why)
			}
		}
	}
}

func (r *run) docsForStatus() {
	need := func(status, kind, name, file string) {
		if !r.reached(status) || r.doc(kind) != nil {
			return
		}
		if kind == "runbook" {
			if there, _ := r.p.Target(path.Join(r.p.Dir, file)); there {
				return
			}
		}
		r.add("docs-for-status", nil, 0, "no %s (%s), which a project that is %s should have", name, file, r.p.Readme.Status)
	}
	l := r.p.Layout
	need(r.stages.Specification, "spec", "specification", l.Spec)
	need(r.stages.Specification, "uat", "acceptance tests", l.UAT)
	need(r.stages.Building, "roadmap", "roadmap", l.Roadmap)
	need(r.stages.Live, "runbook", "runbook", l.Runbook)
}

func (r *run) decisions() {
	spec := r.doc("spec")
	if spec == nil {
		return
	}
	records := map[int]bool{}
	for _, d := range r.p.Docs {
		if d.ADR != nil {
			records[d.ADR.Number] = true
		}
	}
	linked := map[int]bool{}
	for _, dec := range r.p.Spec.Decisions {
		for _, n := range dec.ADRs {
			linked[n] = true
			if !records[n] {
				r.add("adr-in-decisions", spec, dec.Line, "links decision %04d, which doesn't exist", n)
			}
		}
	}
	for i := range r.p.Docs {
		d := &r.p.Docs[i]
		if d.ADR != nil && !linked[d.ADR.Number] && !d.ADR.Settled() {
			r.add("adr-in-decisions", d, 1, "decision %04d isn't in the specification's decisions table", d.ADR.Number)
		}
	}
}

func (r *run) adrStatus() {
	for i := range r.p.Docs {
		d := &r.p.Docs[i]
		switch {
		case d.ADR == nil:
		case d.ADR.StatusLine == 0:
			r.add("adr-status", d, 1, "decision %04d has no status", d.ADR.Number)
		case d.ADR.Status == "":
			r.add("adr-status", d, d.ADR.StatusLine, "decision %04d's status isn't %s", d.ADR.Number, docs.ADRStatusList())
		case d.ADR.Status == "proposed" && r.past(r.stages.Specification):
			r.add("adr-status", d, d.ADR.StatusLine, "decision %04d is still proposed, though the project is %s", d.ADR.Number, r.p.Readme.Status)
		}
	}
}

// duplicates finds a number used twice. Both rows show, but nothing that names the number can say which it means.
func (r *run) duplicates() {
	twice := func(d *Doc, what string) func(id string, line int) {
		first := map[string]int{}
		return func(id string, line int) {
			if at, ok := first[id]; ok {
				r.add("duplicate-ids", d, line, "%s %s is on line %d as well as line %d", what, id, at, line)
				return
			}
			first[id] = line
		}
	}
	step := twice(r.doc("roadmap"), "step")
	for _, ph := range r.p.Roadmap.Phases {
		for _, s := range ph.Steps {
			step(s.ID, s.Line)
		}
	}
	criterion := twice(r.doc("uat"), "criterion")
	for _, ph := range r.p.UAT.Phases {
		for _, c := range ph.Criteria {
			criterion(c.ID, c.Line)
		}
	}
}

func (r *run) refs() {
	roadmap := r.doc("roadmap")
	steps, criteria := map[string]bool{}, map[string]bool{}
	for _, ph := range r.p.Roadmap.Phases {
		for _, s := range ph.Steps {
			steps[s.ID] = true
		}
	}
	for _, ph := range r.p.UAT.Phases {
		for _, c := range ph.Criteria {
			criteria[c.ID] = true
		}
	}
	for _, ph := range r.p.Roadmap.Phases {
		for _, s := range ph.Steps {
			if r.doc("uat") != nil {
				for _, c := range s.Criteria {
					if !criteria[c] {
						r.add("uat-refs", roadmap, s.Line, "step %s names criterion %s, which the acceptance tests don't have", s.ID, c)
					}
				}
			}
			for _, n := range s.Needs {
				there := steps[n]
				if project, id, other := strings.Cut(n, "#"); other {
					repo, name, _ := strings.Cut(project, "/")
					there = r.p.Step(repo, name, id)
				}
				if !there {
					r.add("needs-refs", roadmap, s.Line, "step %s needs %s, which doesn't exist", s.ID, n)
				}
			}
		}
	}
}

func (r *run) links() {
	for i := range r.p.Docs {
		d := &r.p.Docs[i]
		for _, l := range d.Links {
			u, err := url.Parse(strings.TrimSpace(l.To))
			if err != nil || u.Scheme != "" || u.Host != "" || l.To == "" {
				continue
			}
			rel := d.Rel
			switch {
			case strings.HasPrefix(u.Path, "/"):
				rel = strings.TrimPrefix(path.Clean(u.Path), "/")
			case u.Path != "":
				rel = path.Join(path.Dir(d.Rel), u.Path)
			}
			if rel == "" || rel == "." {
				continue // the repo itself
			}
			if rel == ".." || strings.HasPrefix(rel, "../") {
				r.add("internal-links", d, l.Line, "%s points outside the repo", l.To)
				continue
			}
			there, anchors := r.p.Target(rel)
			switch {
			case !there:
				r.add("internal-links", d, l.Line, "%s points at nothing", l.To)
			case u.Fragment != "" && anchors != nil && !anchors[u.Fragment]:
				r.add("internal-links", d, l.Line, "%s names a heading that isn't there", l.To)
			}
		}
	}
}

func (r *run) questions() {
	if !r.past(r.stages.Specification) {
		return
	}
	for _, q := range r.p.Spec.Questions {
		if !q.Closed {
			r.add("design-gate-questions", r.doc("spec"), q.Line, "question %s is still open, though the project is %s", q.Number, r.p.Readme.Status)
		}
	}
}

// liveUAT finds the phases of a live project with fewer than half their criteria ticked.
func (r *run) liveUAT() {
	if !r.reached(r.stages.Live) {
		return
	}
	for _, ph := range r.p.UAT.Phases {
		done := 0
		for _, c := range ph.Criteria {
			if c.Ticked || c.NA {
				done++
			}
		}
		if n := len(ph.Criteria); done*2 < n {
			r.add("live-uat-ticked", r.doc("uat"), ph.Line, "%s has %d of %d criteria ticked", ph.Title, done, n)
		}
	}
}

// statusBehind finds a status the roadmap has overtaken: every step done and not yet live, or half of them done and not
// yet building.
func (r *run) statusBehind() {
	done, total := r.p.Roadmap.Progress()
	st := r.p.Readme.Status
	if total == 0 || !slices.Contains(r.statuses, st) || st == r.stages.Retired {
		return
	}
	switch before := func(s string) bool { return slices.Contains(r.statuses, s) && !r.reached(s) }; {
	case done == total && before(r.stages.Live):
		r.add("status-behind", r.doc("readme"), 0, "every step is done (%d), but the status is still %s", total, st)
	case done*2 >= total && before(r.stages.Building):
		r.add("status-behind", r.doc("readme"), 0, "%d of %d steps are done, but the status is still %s", done, total, st)
	}
}

// dates finds ticks with no date. A list of checkboxes rarely has any, so they aren't looked for there.
func (r *run) dates() {
	for _, ph := range r.p.Roadmap.Phases {
		for _, s := range ph.Steps {
			if s.Done && s.Date == "" && !r.p.Roadmap.Boxes {
				r.add("step-date", r.doc("roadmap"), s.Line, "step %s is done but has no date", s.ID)
			}
		}
	}
	for _, ph := range r.p.UAT.Phases {
		for _, c := range ph.Criteria {
			if c.Ticked && c.Date == "" && !r.p.UAT.Boxes {
				r.add("step-date", r.doc("uat"), c.Line, "criterion %s is ticked but has no date", c.ID)
			}
		}
	}
}
