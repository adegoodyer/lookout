package docs

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

var vocab = repoconfig.DefaultVocabulary

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadme(t *testing.T) {
	r := ParseReadme(read(t, "README.md"), vocab)
	if r.Title != "ledger" || r.Status != "building" || len(r.Facts) != 3 || r.Facts[2].Value != "apps/ledger" {
		t.Errorf("%+v", r)
	}
	// no facts table: the Status line counts; a status the vocabulary doesn't know is noted, not kept
	r = ParseReadme([]byte("# x\n\nStatus: **live** - since May\n"), vocab)
	if r.Status != "live" {
		t.Errorf("status line: %+v", r)
	}
	r = ParseReadme([]byte("# x\n\nStatus: **paused**\n"), vocab)
	if r.Status != "" || len(r.Unreadable) != 1 || r.Unreadable[0].Line != 3 {
		t.Errorf("unknown status: %+v", r)
	}
}

func TestSpec(t *testing.T) {
	s := ParseSpec(read(t, "01-specification.md"), vocab, Place{Rel: "docs/01-specification.md", Records: "docs/adr/*.md"})
	if len(s.Decisions) != 3 || s.Decisions[0].Topic != "Level" || !slices.Equal(s.Decisions[1].ADRs, []int{3, 2}) || s.Decisions[2].ADRs != nil {
		t.Errorf("decisions: %+v", s.Decisions)
	}
	if s.Decisions[0].Line != 6 {
		t.Errorf("decision line: %d", s.Decisions[0].Line)
	}
	closed := []bool{}
	for _, q := range s.Questions {
		closed = append(closed, q.Closed)
	}
	// struck through, "closed" answer, open, struck with "Decided"
	if !slices.Equal(closed, []bool{true, true, false, true}) || s.Questions[0].Text != "Which branch syncs?" {
		t.Errorf("questions: %+v", s.Questions)
	}
	// a numbered list works too
	s = ParseSpec([]byte("# S\n\n## Open Questions\n1. **Reach**: LAN only?\n2. ~~Writing pages~~\n"), vocab, Place{Rel: "docs/01-specification.md", Records: "docs/adr/*.md"})
	if len(s.Questions) != 2 || s.Questions[0].Closed || !s.Questions[1].Closed || s.Questions[0].Line != 4 {
		t.Errorf("list questions: %+v", s.Questions)
	}
}

func TestUAT(t *testing.T) {
	u := ParseUAT(read(t, "02-user-acceptance-tests.md"), vocab)
	ids := []string{}
	for _, ph := range u.Phases {
		ids = append(ids, ph.ID)
	}
	if !slices.Equal(ids, []string{"0", "1a", "X", "N"}) {
		t.Fatalf("phases: %v", ids)
	}
	c := u.Phases[0].Criteria
	if len(c) != 3 || !c[0].Ticked || c[0].Date != "2026-12-20" || !c[0].Automated || c[0].Line != 10 {
		t.Errorf("0.1: %+v", c[0])
	}
	if c[1].Ticked || !strings.Contains(c[1].Text, "a | b") {
		t.Errorf("0.2 - a pipe in code splits the cell: %+v", c[1])
	}
	if !c[2].NA || c[2].Ticked {
		t.Errorf("0.3 N/A: %+v", c[2])
	}
	if u.Phases[1].Title != "Boards" || len(u.Phases[1].Criteria) != 2 {
		t.Errorf("1a: %+v", u.Phases[1])
	}
	if n := u.Phases[3].Criteria[0]; n.ID != "N.1" || !n.Ticked || n.Text != "A foreign Host" {
		t.Errorf("N.1: %+v", n)
	}
	if done, total := u.Ticked(); done != 4 || total != 7 {
		t.Errorf("ticked %d / %d, want 4 / 7 (the N/A counts)", done, total)
	}
	if len(u.Unreadable) != 0 {
		t.Errorf("the sign-off table isn't a criteria table: %+v", u.Unreadable)
	}
}

func TestRoadmap(t *testing.T) {
	r := ParseRoadmap(read(t, "03-roadmap.md"), vocab)
	got := []string{}
	for _, ph := range r.Phases {
		got = append(got, ph.ID+"|"+ph.Title)
	}
	if !slices.Equal(got, []string{"D|Design", "1a|Skeleton and Boards (v0.1)", "later-offline-fixes|Later - Offline - Fixes"}) {
		t.Fatalf("phases: %q", got)
	}
	ph := r.Phases[1]
	if ph.DoneWhen != "Done when you run a week's work on a board." {
		t.Errorf("done when: %q", ph.DoneWhen)
	}
	s1, s2 := ph.Steps[0], ph.Steps[1]
	if s1.ID != "1.1" || !s1.Done || s1.Date != "2026-12-21" || s1.Text != "config" || s1.Line != 13 {
		t.Errorf("1.1: %+v", s1)
	}
	if !slices.Equal(s1.Criteria, []string{"1.1", "1.5", "1.6", "1.7", "1.8", "X.1"}) || !slices.Equal(s1.Needs, []string{"D.1"}) {
		t.Errorf("1.1 refs: %+v", s1)
	}
	// "done:" in a step's text isn't the tick; a cross-project need is a ref, free text a note
	if s2.Done || !slices.Equal(s2.Needs, []string{"1.1", "proxmox/hub#3.2"}) || !slices.Equal(s2.Notes, []string{"hub's sync on prod"}) {
		t.Errorf("1.2: %+v", s2)
	}
	fixes := r.Phases[2].Steps
	if len(fixes) > 0 && fixes[0].Label() != "" {
		t.Errorf("a step without a number is shown as %q", fixes[0].Label())
	}
	if len(fixes) != 2 || fixes[0].ID != "later-offline-fixes.1" || !fixes[0].Done || fixes[1].Done {
		t.Errorf("steps with no # column: %+v", fixes)
	}
	if done, total := r.Progress(); done != 3 || total != 5 {
		t.Errorf("progress %d / %d", done, total)
	}
}

func TestADR(t *testing.T) {
	a := ParseADR("docs/adr/0003-github-sign-in.md", read(t, "adr/0003-github-sign-in.md"))
	if a.Number != 3 || a.Title != "GitHub and Google sign-in" || a.Status != "accepted" || a.Date != "2026-12-14" || !slices.Equal(a.Supersedes, []int{2}) {
		t.Errorf("0003: %+v", a)
	}
	a = ParseADR("0002-authentik.md", read(t, "adr/0002-authentik.md"))
	if a.Status != "superseded" || a.Date != "2026-12-14" {
		t.Errorf("0002: %+v", a)
	}
	a = ParseADR("0004-odd.md", read(t, "adr/0004-odd.md"))
	if a.Status != "" || len(a.Unreadable) != 1 || a.Unreadable[0].Line != 3 {
		t.Errorf("0004: %+v", a)
	}
}

func TestSplitRow(t *testing.T) {
	for in, want := range map[string][]string{
		"| a | b |":             {"a", "b"},
		"| `x | y` | z |":       {"`x | y`", "z"},
		`| a \| b | c |`:        {"a | b", "c"},
		"|✅ 2026-12-23|0.1|ok|": {"✅ 2026-12-23", "0.1", "ok"},
	} {
		if got := splitRow(in); !slices.Equal(got, want) {
			t.Errorf("splitRow(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusInAListAndSkipped(t *testing.T) {
	if r := ParseReadme([]byte("# x\n\n- status: **live** - since May\n- owner: you\n"), vocab); r.Status != "live" {
		t.Errorf("status in a list item: %+v", r)
	}
	r := ParseRoadmap([]byte("# R\n\n## Phase 1 - A\n| ✓ | # | Step |\n| - | - | ---- |\n| ✅ 2026-12-01 | 1.1 | a |\n| dropped 2026-12-02 | 1.2 | b |\n| ➖ | 1.3 | c |\n| ⬜ | 1.4 | d |\n| N/A - out of scope | 1.5 | e |\n"), vocab)
	got := []bool{}
	for _, s := range r.Phases[0].Steps {
		got = append(got, s.Skipped)
	}
	if !slices.Equal(got, []bool{false, true, true, false, true}) {
		t.Errorf("skipped: %v", got)
	}
	if done, total := r.Progress(); done != 4 || total != 5 {
		t.Errorf("progress %d / %d", done, total)
	}
}

// The first mark in a tick cell decides, so a half-done row is still to do.
func TestHalfDoneIsToDo(t *testing.T) {
	r := ParseRoadmap([]byte("# R\n\n## Phase 1 - A\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ in git ✅ 2026-12-01 - you: the rest | 1.1 | a |\n| ✅ 2026-12-02 - the ⬜ part moved to 1.3 | 1.2 | b |\n"), vocab)
	if s := r.Phases[0].Steps; s[0].Done || s[0].Skipped || s[0].Date != "" || !s[1].Done || s[1].Date != "2026-12-02" {
		t.Errorf("steps: %+v", s)
	}
	u := ParseUAT([]byte("# U\n\n## 1 - A\n| ✓ | # | Criterion |\n| - | - | --------- |\n| ⬜ N/A on dev, ✅ on prod | 1.1 | a |\n"), vocab)
	if c := u.Phases[0].Criteria[0]; c.Ticked || c.NA {
		t.Errorf("criterion: %+v", c)
	}
}

// A step is the reader's when something in bold starts with the word, in the step or its tick cell - and not when the
// word is only part of one, or outside the bold.
func TestYours(t *testing.T) {
	for cell, want := range map[string]bool{
		"**you - the deploy key**: a key":           true,
		"**release v0.2.0** - **you**: try it":      true,
		"**You - one real export**":                 true,
		"⬜ in git ✅ 2026-10-21 - **you**: the rest": true,
		"**your settings**":                         false,
		"**you're signed in** page":                 false,
		"**release** you can try":                   false,
		"**walk with you**":                         false,
	} {
		if got := yours(cell, repoconfig.DefaultVocabulary); got != want {
			t.Errorf("%q: %v", cell, got)
		}
	}
}

func TestShortStep(t *testing.T) {
	r := ParseRoadmap([]byte("## Phase 1 - A\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ | 1.1 | **you - the key**: made |\n| ⬜ | 1.2 | **try it** - **you** |\n| ⬜ | 1.3 | **you** |\n"), repoconfig.DefaultVocabulary)
	for i, want := range []string{"the key: made", "try it - you", "you"} {
		if s := r.Phases[0].Steps[i]; s.Short != want || !s.Yours {
			t.Errorf("%s: %q yours %v, want %q", s.ID, s.Short, s.Yours, want)
		}
	}
}

// The current step follows the latest tick, not the first gap.
func TestCurrent(t *testing.T) {
	const head = "| ✓ | # | Step |\n| - | - | ---- |\n"
	for name, c := range map[string]struct{ md, want string }{
		"after the last tick":            {"## Phase 1 - A\n\n" + head + "| ✅ 2027-01-01 | 1.1 | a |\n| ⬜ | 1.2 | b |\n\n## Phase 2 - B\n\n" + head + "| ⬜ | 2.1 | c |\n| ✅ 2027-01-02 | 2.2 | d |\n| ⬜ | 2.3 | e |\n", "2.3"},
		"earlier in the same phase":      {"## Phase 1 - A\n\n" + head + "| ⬜ | 1.1 | a |\n\n## Phase 2 - B\n\n" + head + "| ⬜ | 2.1 | c |\n| ✅ 2027-01-02 | 2.2 | d |\n", "2.1"},
		"the phase after a finished one": {"## Phase 1 - A\n\n" + head + "| ⬜ | 1.1 | a |\n\n## Phase 2 - B\n\n" + head + "| ✅ 2027-01-02 | 2.1 | c |\n\n## Phase 3 - C\n\n" + head + "| ⬜ | 3.1 | d |\n", "3.1"},
		"back to what was left behind":   {"## Phase 1 - A\n\n" + head + "| ⬜ | 1.1 | a |\n\n## Phase 2 - B\n\n" + head + "| ✅ 2027-01-02 | 2.1 | c |\n", "1.1"},
		"no dates: the first one left":   {"## Phase 1 - A\n\n" + head + "| ⬜ | 1.1 | a |\n| ✅ | 1.2 | b |\n| ⬜ | 1.3 | c |\n", "1.1"},
		"a fix ticked in a side list":    {"## Phase 1 - A\n\n" + head + "| ✅ 2027-01-01 | 1.1 | a |\n| ⬜ | 1.2 | b |\n\n## Later on\n\n" + head + "| ✅ 2027-01-09 | x | c |\n| ⬜ | y | d |\n", "1.2"},
		"nothing left":                   {"## Phase 1 - A\n\n" + head + "| ✅ 2027-01-02 | 1.1 | a |\n", ""},
	} {
		r := ParseRoadmap([]byte(c.md), repoconfig.DefaultVocabulary)
		got := ""
		if i, j := r.Current(); i >= 0 {
			got = r.Phases[i].Steps[j].ID
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestYourPart(t *testing.T) {
	for cell, want := range map[string]string{
		"**release `v0.2.0`** - **you**: try `it`":                        "try it",
		"**release v0.2.0** and **you - walkthrough**: say tag":           "walkthrough: say tag",
		"**you - the key**: made and stored":                              "made and stored",
		"**You - the key**":                                               "",
		"**walk through it** - **you**":                                   "",
		"**the key**: made. **You**: store it":                            "store it",
		"**release** - **you**: install it - later: **you** - the review": "the review",
		"**release** you can try":                                         "",
	} {
		r := ParseRoadmap([]byte("## Phase 1 - A\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ | 1.1 | "+cell+" |\n"), repoconfig.DefaultVocabulary)
		if got := r.Phases[0].Steps[0].Part; got != want {
			t.Errorf("%q: %q, want %q", cell, got, want)
		}
	}
	r := ParseRoadmap([]byte("## Phase 1 - A\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ⬜ in git - **you**: the rest | 1.1 | **alerts** |\n"), repoconfig.DefaultVocabulary)
	if got := r.Phases[0].Steps[0].Part; got != "the rest" {
		t.Errorf("from the tick cell: %q", got)
	}
}

func TestStepName(t *testing.T) {
	for text, want := range map[string]string{
		"watcher: fsnotify on every doc":                "watcher",
		"release v0.6.0 and you - walkthrough: say tag": "release v0.6.0",
		"the token (mode 600) and you":                  "the token",
		"a page for them and you":                       "a page for them",
		"a page for the bayou - with maps":              "a page for the bayou",
		"CSV import for the first provider":             "CSV import for the first provider",
		"you and me":                                    "you and me",
	} {
		if got := stepName(text, "you"); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
