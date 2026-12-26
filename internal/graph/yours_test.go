package graph

import (
	"strings"
	"testing"
)

// UAT 4.18: your steps are split by whether they can start, and one that can't says what it waits for.
func TestYours(t *testing.T) {
	b := boardOf(t, map[string]string{
		"one": "## Phase 1 - Start\n\n" + head +
			"| ✅ | 1.1 | First | | |\n" +
			"| ⬜ | 1.2 | **you** - follows a finished step | | |\n" +
			"| ⬜ | 1.3 | **you** - follows an open step | | |\n" +
			"| ⬜ | 1.4 | **you** - waits elsewhere | | 1.1, 1.2, two#1.1, example/two#1.1 |\n" +
			"| ✅ | 1.5 | **you** - finished | | |\n\n" +
			"## Phase 2 - Next\n\n" + head +
			"| ⬜ | 2.1 | **you** - first of its phase | | |\n" +
			"| ⬜ | 2.2 | **you** - has all it needs | | 1.1 |\n\n" +
			"## Phase 3 - Last\n\n" + head +
			"| ✅ | 3.1 | Done early | | |\n" +
			"| ⬜ | 3.2 | **you** - follows a finished step, with open ones before that | | |\n",
		"three": "## Phase 1 - Start\n\n" + head +
			"| ⬜ | 1.1 | Needs a later step | | 1.2 |\n" +
			"| ⬜ | 1.2 | **you** - what it needs | | |\n",
		"two": "## Phase 1 - Start\n\n" + head +
			"| ⬜ | 1.1 | Somebody else's | | |\n" +
			"| ⬜ | 1.2 | **you** - names no such step | | 9.9 |\n" +
			"| ⬜ | 1.3 | **you** - needs only words | | the router |\n",
	})
	ready, coming := Yours(b)
	var waiting []Own
	for _, c := range coming {
		waiting = append(append(waiting, c.Next), c.More...)
	}
	say := func(steps []Own) string {
		var out []string
		for _, o := range steps {
			s := o.P.Name + " " + o.Step.ID
			for i, w := range o.After {
				s += []string{" after ", ", "}[min(i, 1)] + strings.TrimSpace(w.Project+" "+w.Step.ID)
			}
			out = append(out, s)
		}
		return strings.Join(out, "; ")
	}
	if got, want := say(ready), "one 1.2; one 2.2; three 1.2"; got != want {
		t.Errorf("ready: %s\nwant   %s", got, want)
	}
	if got, want := say(waiting), "one 1.3 after 1.2; one 1.4 after 1.2, two 1.1; one 2.1 after 1.4; one 3.2 after 2.2; two 1.2 after 1.1; two 1.3 after 1.2"; got != want {
		t.Errorf("coming: %s\nwant    %s", got, want)
	}
	if len(coming) != 2 || len(coming[0].More) != 3 || !coming[0].Next.After[0].Step.Yours || coming[1].Next.After[0].Step.Yours {
		t.Errorf("by project: %+v", coming)
	}
}
