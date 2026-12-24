package docs

import "testing"

func TestHeadings(t *testing.T) {
	got := Headings([]byte("# The `ledger` app\n\n## Scope\n\ntext\n\n## Scope\n\nUnderlined\n---\n\n```\n# not one\n```\n"))
	want := []Heading{{1, "The ledger app", "the-ledger-app", 1}, {2, "Scope", "scope", 3}, {2, "Scope", "scope-1", 7}, {2, "Underlined", "underlined", 9}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%+v, want %+v", got[i], want[i])
		}
	}
}

// Two steps with one id still have a place each.
func TestAnchors(t *testing.T) {
	a := anchors("step")
	for _, c := range []struct{ id, want string }{{"1.2", "step-1.2"}, {"1.2", "step-1.2-again-2"}, {"", "step-line-9"}, {"X.1", "step-x.1"}} {
		if got := a(c.id, 9); got != c.want {
			t.Errorf("%q: %s, want %s", c.id, got, c.want)
		}
	}
}
