package http

import (
	"strings"
	"testing"
)

func TestPie(t *testing.T) {
	for _, c := range []struct {
		done, total int
		want, not   string
	}{
		{0, 5, `stroke-dasharray="0 100"`, "full"},
		{1, 3, `stroke-dasharray="33 100"`, "full"},
		{199, 200, "99% of steps done", "full"},
		{5, 5, "all steps done", "slice"},
	} {
		got := string(pie(c.done, c.total, "steps done"))
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%d of %d: %s", c.done, c.total, got)
		}
	}
	if pie(0, 0, "steps done") != "" {
		t.Error("a pie of nothing")
	}
}
