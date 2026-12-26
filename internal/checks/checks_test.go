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

// with other statuses the checks go by what each means, and a stage no status stands for is never reached
func TestStagesOfYourOwn(t *testing.T) {
	v := repoconfig.DefaultVocabulary
	v.Statuses, v.Stages = []string{"planned", "active", "shipped", "archived"}, repoconfig.Stages{Building: "active", Live: "shipped", Retired: "archived"}
	for status, want := range map[string]int{"planned": 1, "active": 1, "shipped": 0, "archived": 0} {
		p := Project{Target: func(string) (bool, map[string]bool) { return true, nil }, Readme: docs.Readme{Status: status},
			Roadmap: docs.Roadmap{Boxes: true, Phases: []docs.Phase{{ID: "1", Steps: []docs.Step{{ID: "1.1", Done: true}}}}}}
		behind := 0
		for _, f := range Run(p, v, repoconfig.Checks{}) {
			if f.Rule == "status-behind" {
				behind++
			}
			if f.Rule == "step-date" {
				t.Error("a list of checkboxes was asked for dates")
			}
		}
		if behind != want {
			t.Errorf("%s: %d findings, want %d", status, behind, want)
		}
	}
}
