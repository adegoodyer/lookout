package docs

import (
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

const boxes = `---
title: Plan
---
# Roadmap

## Milestone 1 - Accounts
Done when a billing export imports.

- [x] 1.1 Accounts (2027-01-10)
  - [ ] a detail of it, not a step
- [ ] **1.2 CSV import**: the first provider
- [-] Receipts as images

## Later
1. [X] 2027-02-01 - Try it for a day
2. [ ] A second provider - **you**: export a file
3. [ ] ~~Budgets~~
- a plain item isn't a step
`

func TestRoadmapFromCheckboxes(t *testing.T) {
	v := vocab
	v.Headings.Phase = []string{"Milestone"}
	r := ParseRoadmap([]byte(boxes), v)
	if len(r.Phases) != 2 || !r.Boxes || len(r.Unreadable) != 0 {
		t.Fatalf("%+v", r)
	}
	one, later := r.Phases[0], r.Phases[1]
	if one.ID != "1" || one.Title != "Accounts" || one.DoneWhen == "" || later.Title != "Later" {
		t.Errorf("phases: %+v", r.Phases)
	}
	a, b, c := one.Steps[0], one.Steps[1], one.Steps[2]
	if len(one.Steps) != 3 || a.ID != "1.1" || !a.Done || a.Date != "2027-01-10" || a.Text != "Accounts" || a.Line != 9 {
		t.Errorf("first: %+v", one.Steps)
	}
	if b.ID != "1.2" || b.Done || b.Name != "CSV import" || !c.Skipped || c.Label() != "" {
		t.Errorf("second and third: %+v %+v", b, c)
	}
	if s := later.Steps; len(s) != 3 || s[0].Date != "2027-02-01" || s[0].Text != "Try it for a day" || !s[1].Yours || s[1].Part != "export a file" || !s[2].Skipped {
		t.Errorf("later: %+v", later.Steps)
	}
	if done, total := r.Progress(); done != 4 || total != 6 {
		t.Errorf("progress %d of %d", done, total)
	}
}

// a doc with a step table is read from its tables alone, so a checklist in its notes doesn't become steps
func TestTablesWinOverCheckboxes(t *testing.T) {
	r := ParseRoadmap([]byte("## 1 - A\n\n| ✓ | # | Step |\n| - | - | - |\n| ⬜ | 1.1 | x |\n\n- [ ] note\n"), vocab)
	if _, total := r.Progress(); total != 1 || r.Boxes {
		t.Errorf("%+v", r)
	}
}

func TestCriteriaFromCheckboxes(t *testing.T) {
	u := ParseUAT([]byte("# Tests\n\n## Imports\n- [x] a file imports `[A]`\n- [ ] X.2 nothing is lost\n"), vocab)
	cs := u.Phases[0].Criteria
	if len(cs) != 2 || !cs[0].Ticked || !cs[0].Automated || cs[0].Label() != "" || cs[0].ID == "" || cs[1].ID != "X.2" || cs[1].Text != "nothing is lost" {
		t.Errorf("%+v", cs)
	}
}

func TestOwnColumnsAndHeadings(t *testing.T) {
	v := vocab
	v.Done, v.Todo = "Done", "To do"
	v.Columns = repoconfig.Columns{ID: []string{"ref"}, Done: []string{"state"}, Step: []string{"work item"}, Needs: []string{"depends on"}, Question: []string{"unknown"}}
	v.Headings = repoconfig.Headings{Phase: []string{"Sprint"}, Questions: []string{"unresolved"}}
	r := ParseRoadmap([]byte("## Sprint 3: Search\n\n| Ref | Work Item | Depends on | State |\n| - | - | - | - |\n| 3.1 | index | | Done 2027-01-02 |\n| 3.2 | page | 3.1 | To do |\n"), v)
	if len(r.Phases) != 1 || r.Phases[0].ID != "3" || len(r.Phases[0].Steps) != 2 {
		t.Fatalf("%+v", r)
	}
	if s := r.Phases[0].Steps; !s[0].Done || s[0].Date != "2027-01-02" || s[1].Done || !slices.Equal(s[1].Needs, []string{"3.1"}) {
		t.Errorf("%+v", s)
	}
	s := ParseSpec([]byte("# S\n\n## Unresolved\n\n| Ref | Unknown |\n| - | - |\n| 1 | which provider? |\n"), v, Place{})
	if len(s.Questions) != 1 || s.Questions[0].Number != "1" {
		t.Errorf("%+v", s)
	}
}

func TestNothingFoundIsSaid(t *testing.T) {
	r := ParseRoadmap([]byte("# Plan\n\n| Task | Owner |\n| - | - |\n| x | me |\n"), vocab)
	if len(r.Unreadable) != 1 || r.Unreadable[0].Line != 3 || !strings.Contains(r.Unreadable[0].Why, "task, owner") {
		t.Errorf("%+v", r.Unreadable)
	}
	if r := ParseRoadmap([]byte("# Plan\n\nSoon.\n"), vocab); len(r.Unreadable) != 1 {
		t.Errorf("%+v", r.Unreadable)
	}
	if r := ParseRoadmap(nil, vocab); len(r.Unreadable) != 0 {
		t.Errorf("empty: %+v", r.Unreadable)
	}
}

func TestRecordFormats(t *testing.T) {
	for _, c := range []struct {
		name, src           string
		number              int
		title, status, date string
		line                int
	}{
		{"0001-use-go.md", "---\nstatus: accepted\ndate: 2027-01-05\n---\n# Use Go\n", 1, "Use Go", "accepted", "2027-01-05", 2},
		{"0002-use-queues.md", "# 2. Use queues\n\nDate: 2027-01-06\n\n## Status\n\nAccepted\n\n## Context\n\nWe wait.\n", 2, "Use queues", "accepted", "2027-01-06", 7},
		{"3-old.md", "# ADR-3: Old way\n\n## Status\n\nSuperceded by [4. New](0004-new.md)\n", 3, "Old way", "superseded", "", 5},
		{"adr-004-new.md", "# New way\n\n* **Status:** Deprecated\n", 4, "New way", "deprecated", "", 3},
		{"ADR_12.md", "# X\n\n**Status**: Rejected (2027-02-01)\n", 12, "X", "rejected", "2027-02-01", 3},
		{"0005-list.md", "# 0005 - A 3-tier app\n\n- Status: proposed (2027-03-01)\n", 5, "A 3-tier app", "proposed", "2027-03-01", 3},
		{"2027-01-05-a-meeting.md", "# 3-tier apps\n", 0, "3-tier apps", "", "", 0},
		{"template.md", "# Title\n", 0, "Title", "", "", 0},
		{"0006-none.md", "# None\n\n## Context\n\nStatus: quo is fine\n", 6, "None", "", "", 0},
	} {
		a := ParseADR("docs/decisions/"+c.name, []byte(c.src))
		if a.Number != c.number || a.Title != c.title || a.Status != c.status || a.Date != c.date || a.StatusLine != c.line {
			t.Errorf("%s: %+v", c.name, a)
		}
	}
	if a := ParseADR("7-x.md", []byte("# X\n\n- Status: accepted\n- Supersedes: ADR-3\n")); !slices.Equal(a.Supersedes, []int{3}) {
		t.Errorf("supersedes: %+v", a)
	}
}

func TestDecisionLinksToAnyFolder(t *testing.T) {
	src := []byte("| Topic | Decision | Why |\n| - | - | - |\n| A | x | [2](decisions/002-x.md) and [theirs](../../other/docs/decisions/003-y.md) |\n| B | y | [4](/apps/me/docs/decisions/004-z.md#why) |\n")
	s := ParseSpec(src, vocab, Place{Rel: "apps/me/docs/spec.md", Records: "apps/me/docs/decisions/*.md"})
	if len(s.Decisions) != 2 || !slices.Equal(s.Decisions[0].ADRs, []int{2}) || !slices.Equal(s.Decisions[1].ADRs, []int{4}) {
		t.Errorf("%+v", s.Decisions)
	}
}

func TestReadmeStatuses(t *testing.T) {
	v := vocab
	v.Statuses = []string{"Planned", "In progress", "In progress (paused)", "Shipped"}
	for src, want := range map[string]string{
		"# x\n\n**Status:** in progress, since May\n":              "In progress",
		"# x\n\nStatus: `Shipped`\n":                               "Shipped",
		"---\nstatus: planned\n---\n# x\n":                         "Planned",
		"# x\n\n| Fact | Value |\n| - | - |\n| Status | Shipped |": "Shipped",
	} {
		if r := ParseReadme([]byte(src), v); r.Status != want || r.Title != "x" {
			t.Errorf("%q: %+v", src, r)
		}
	}
}

func TestFrontMatterKeepsLines(t *testing.T) {
	if h := Headings([]byte("---\nstatus: x\n---\n# A\n")); len(h) != 1 || h[0].Line != 4 || h[0].Text != "A" {
		t.Errorf("%+v", h)
	}
	for _, same := range []string{"---\n\nA rule, not front matter\n\n---\n", "---\nstatus: never closed\n", "# A\n---\n"} {
		if string(Body([]byte(same))) != same {
			t.Errorf("changed %q", same)
		}
	}
}
