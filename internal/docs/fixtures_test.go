package docs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestFixtures reads real docs - every app under $OVERWATCH_FIXTURES/apps - and checks that every row with a tick mark
// is either parsed or reported as unreadable, with nothing parsed twice or invented. It is skipped unless
// OVERWATCH_FIXTURES is set, so this repository's CI never needs anyone's docs: it runs where the docs are (task
// test:fixtures beside them). Problems in the docs themselves are logged, not failed.
func TestFixtures(t *testing.T) {
	root := os.Getenv("OVERWATCH_FIXTURES")
	if root == "" {
		t.Skip("set OVERWATCH_FIXTURES to a repo with apps/*/docs to check the parsers against real docs")
	}
	marked := regexp.MustCompile(`^\|\s*(` + regexp.QuoteMeta(vocab.Done) + "|" + regexp.QuoteMeta(vocab.Todo) + `)`)
	apps, _ := filepath.Glob(filepath.Join(root, "apps", "*"))
	for _, app := range apps {
		name := filepath.Base(app)
		if strings.HasPrefix(name, "_") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(app, "README.md")); err == nil {
			r := ParseReadme(b, vocab)
			if r.Status == "" {
				t.Logf("%s/README.md - doc problem: no status found %v", name, r.Unreadable)
			}
			t.Logf("%-22s status %s", name, r.Status)
		}
		check := func(doc string, lines, done map[int]bool, unreadable []Unreadable, summary string) {
			b, _ := os.ReadFile(filepath.Join(app, doc))
			reported := map[int]bool{}
			for _, x := range unreadable {
				reported[x.Line] = true
				t.Logf("%s/%s:%d - doc problem: %s", name, doc, x.Line, x.Why)
			}
			for i, l := range strings.Split(string(b), "\n") {
				if marked.MatchString(l) && !lines[i+1] && !reported[i+1] {
					t.Errorf("%s/%s:%d: a marked row neither parsed nor reported: %.80s", name, doc, i+1, l)
				}
				// the state too, not just that the row was read: the mark it starts with decides
				if m := marked.FindStringSubmatch(l); m != nil && lines[i+1] && done[i+1] != (m[1] == vocab.Done) {
					t.Errorf("%s/%s:%d: starts with %s but parsed as done=%v: %.80s", name, doc, i+1, m[1], done[i+1], l)
				}
			}
			t.Logf("%-22s %s", name, summary)
		}
		if b, err := os.ReadFile(filepath.Join(app, "docs/02-user-acceptance-tests.md")); err == nil {
			u := ParseUAT(b, vocab)
			lines, done := map[int]bool{}, map[int]bool{}
			for _, ph := range u.Phases {
				for _, c := range ph.Criteria {
					if lines[c.Line] {
						t.Errorf("%s UAT line %d parsed twice", name, c.Line)
					}
					lines[c.Line], done[c.Line] = true, c.Ticked || c.NA
				}
			}
			n, total := u.Ticked()
			check("docs/02-user-acceptance-tests.md", lines, done, u.Unreadable, fmt.Sprintf("UAT %d / %d", n, total))
		}
		if b, err := os.ReadFile(filepath.Join(app, "docs/03-roadmap.md")); err == nil {
			r := ParseRoadmap(b, vocab)
			lines, done := map[int]bool{}, map[int]bool{}
			for _, ph := range r.Phases {
				for _, s := range ph.Steps {
					lines[s.Line], done[s.Line] = true, s.Done || s.Skipped
				}
			}
			n, total := r.Progress()
			check("docs/03-roadmap.md", lines, done, r.Unreadable, fmt.Sprintf("roadmap %d / %d in %d phases", n, total, len(r.Phases)))
		}
		if b, err := os.ReadFile(filepath.Join(app, "docs/01-specification.md")); err == nil {
			s := ParseSpec(b, vocab, Place{Rel: "docs/01-specification.md", Records: "docs/adr/*.md"})
			open := 0
			for _, q := range s.Questions {
				if !q.Closed {
					open++
				}
			}
			for _, x := range s.Unreadable {
				t.Logf("%s spec:%d - doc problem: %s", name, x.Line, x.Why)
			}
			t.Logf("%-22s spec %d decisions, %d of %d questions open", name, len(s.Decisions), open, len(s.Questions))
		}
		adrs, _ := filepath.Glob(filepath.Join(app, "docs/adr/*.md"))
		for _, f := range adrs {
			b, _ := os.ReadFile(f)
			if a := ParseADR(f, b); a.Status == "" || a.Number == 0 || a.Title == "" {
				t.Errorf("%s %s: %+v", name, filepath.Base(f), a)
			}
		}
	}
}
