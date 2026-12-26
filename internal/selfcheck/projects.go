package selfcheck

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
	"github.com/adegoodyer/overwatch/internal/setup"
)

// projectsRead says what was read from each project, and what is there but wasn't: the board leaves a part blank without
// a word when its file has another name.
func projectsRead(r *Report, cfg *repoconfig.Config, snap *repos.Snapshot) {
	b := board.Build(cfg)
	for _, p := range snap.Projects {
		bp := b.Project(p.Repo, p.Name)
		if bp == nil {
			continue
		}
		v, sv := bp.Default(), p.Versions[0]
		r.add(OK, "%s: %s", p.ID, contents(v))
		for _, d := range v.Docs {
			if d.Problem != "" {
				r.add(Warn, "%s: %s: %s", p.ID, d.Rel, d.Problem)
			}
			for _, u := range d.Unreadable {
				r.add(Warn, "%s: %s:%d: %s", p.ID, d.Rel, u.Line, u.Why)
			}
			if d.Kind == "adr" && d.ADR == nil && d.Problem == "" && !beside(d.Rel) {
				r.add(Warn, "%s: %s isn't read as a decision record: its name doesn't start with a number, such as 0002-", p.ID, d.Rel)
			}
			if d.ADR != nil && d.ADR.StatusLine == 0 {
				r.add(Warn, "%s: %s has no status: a Status line, a status field at the top or a Status heading", p.ID, d.Rel)
			}
		}
		elsewhere(r, p, sv, v)
	}
}

// contents is what a project's docs hold, in one line.
func contents(v *board.View) string {
	s := v.Summary
	var parts []string
	add := func(there bool, format string, args ...any) {
		if there {
			parts = append(parts, fmt.Sprintf(format, args...))
		}
	}
	add(s.Status != "", "status %s", s.Status)
	add(s.StepsTotal > 0, "%d of %d steps done in %d phase(s)", s.StepsDone, s.StepsTotal, len(v.Roadmap.Phases))
	add(s.UATTotal > 0, "%d of %d criteria met", s.UATDone, s.UATTotal)
	add(len(v.Spec.Decisions) > 0, "%d decision(s) in the specification", len(v.Spec.Decisions))
	add(len(v.Spec.Questions) > 0, "%d question(s), %d open", len(v.Spec.Questions), s.QuestionsOpen)
	add(len(v.ADRs) > 0, "%d decision record(s)", len(v.ADRs))
	if parts == nil {
		return "nothing on its plan was read"
	}
	return strings.Join(parts, "; ")
}

// beside is a file that belongs in a decisions folder without being a record.
func beside(rel string) bool {
	n := strings.ToLower(strings.TrimSuffix(path.Base(rel), ".md"))
	return n == "readme" || n == "index" || strings.Contains(n, "template")
}

// elsewhere finds a doc the project has under another name than the config gives.
func elsewhere(r *Report, p *repos.Project, sv *repos.Version, v *board.View) {
	has := map[string]bool{}
	for _, d := range v.Docs {
		has[d.Kind] = true
	}
	found := setup.Find(filepath.Join(sv.Checkout.Path, filepath.FromSlash(sv.Dir)))
	for _, k := range []struct{ kind, key, what, want string }{
		{"spec", "spec", "specification", p.Layout.Spec}, {"uat", "uat", "acceptance tests", p.Layout.UAT},
		{"roadmap", "roadmap", "roadmap", p.Layout.Roadmap}, {"adr", "adrs", "decision records", p.Layout.ADRs},
	} {
		if at := found[k.key]; at != "" && !has[k.kind] && at != k.want {
			r.add(Warn, "%s: no %s at %s, but %s is there - set docs.%s to it, if that is what it is", p.ID, k.what, k.want, at, k.key)
		}
	}
}
