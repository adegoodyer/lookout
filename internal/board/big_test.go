package board

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// UAT N.10: a 5 MB doc says it is too large, 2,000 decision records are read in good time, and the rest is as normal.
func TestBigDocs(t *testing.T) {
	r, cfg := newRepo(t)
	r.write("apps/ledger/docs/01-specification.md", spec+strings.Repeat("a long line of prose that goes on\n", 5<<20/34))
	for i := 2; i <= 2000; i++ {
		r.write(fmt.Sprintf("apps/ledger/docs/adr/%04d-x.md", i), fmt.Sprintf("# %04d - Choice %d\n\n- Status: accepted\n\n## Context\nSome *words*.\n", i, i))
	}
	bl := NewBuilder(cfg)
	b := bl.Build()
	v := b.Project("example", "ledger").Main
	if d := v.Doc("spec"); !strings.Contains(d.Problem, "too large") {
		t.Errorf("the big doc: %q", d.Problem)
	}
	if v.Summary.ADRAccepted != 1999 || v.Summary.StepsTotal != 2 {
		t.Errorf("the rest: %+v", v.Summary)
	}
	again := bl.Build()
	if b.Took > 15*time.Second || again.Took > 3*time.Second {
		t.Errorf("first %s, again %s", b.Took, again.Took)
	}
	t.Logf("first %s, again %s", b.Took.Round(time.Millisecond), again.Took.Round(time.Millisecond))
}
