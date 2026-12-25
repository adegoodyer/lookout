package checks

import (
	"testing"

	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

func TestStatusBehind(t *testing.T) {
	for _, c := range []struct {
		status      string
		done, total int
		want        string
	}{
		{"specification", 39, 39, "every step is done (39), but the status is still specification"},
		{"specification", 5, 10, "5 of 10 steps are done, but the status is still specification"},
		{"specification", 4, 10, ""},
		{"building", 9, 10, ""},
		{"building", 10, 10, "every step is done (10), but the status is still building"},
		{"live", 10, 10, ""},
		{"retired", 10, 10, ""},
		{"", 10, 10, ""}, // no status at all: nothing to be behind
		{"idea", 0, 0, ""},
	} {
		steps := make([]docs.Step, c.total)
		for i := range c.done {
			steps[i].Done = true
		}
		p := Project{Target: func(string) (bool, map[string]bool) { return true, nil }, Layout: repoconfig.DefaultDocs, Readme: docs.Readme{Status: c.status}, Roadmap: docs.Roadmap{Phases: []docs.Phase{{ID: "1", Steps: steps}}}}
		got := ""
		for _, f := range Run(p, repoconfig.DefaultVocabulary, repoconfig.Checks{Disable: []string{"step-date"}}) {
			if f.Rule == "status-behind" {
				got = f.Text
			}
		}
		if got != c.want {
			t.Errorf("%s with %d of %d: %q, want %q", c.status, c.done, c.total, got, c.want)
		}
	}
}
