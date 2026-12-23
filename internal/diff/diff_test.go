package diff

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func show(hs []Hunk) string {
	var b strings.Builder
	for _, h := range hs {
		fmt.Fprintf(&b, "@%d ", h.Line)
		for _, p := range h.Parts {
			switch p.Op {
			case "del":
				b.WriteString("[-" + p.Text + "-]")
			case "ins":
				b.WriteString("[+" + p.Text + "+]")
			default:
				b.WriteString(p.Text)
			}
		}
	}
	return b.String()
}

func TestWords(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"nothing":                 {"a\nb\n", "a\nb\n", ""},
		"a word":                  {"one\nthe old plan\nthree\n", "one\nthe new plan\nthree\n", "@1 one\nthe [-old-][+new+] plan\nthree"},
		"a tick":                  {"| ⬜ | 1.1 | x |\n", "| ✅ | 1.1 | x |\n", "@1 | [-⬜-][+✅+] | 1.1 | x |"},
		"a table lined up again":  {"| a | b |\n| - | --- |\n| x | y |\n", "| a    | b    |\n| - | ------ |\n| x | y |\n", ""},
		"a line added at the end": {"a\n", "a\nb\n", "@1 a\n[+b+]"},
		"markup stays text":       {"x\n", "<script>\n", "@1 [-x-][+<script>+]"},
	} {
		if got := strings.TrimSuffix(show(Words(c.from, c.to)), "\n"); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, c.want)
		}
	}
}

// Changes far apart are hunks of their own; near ones share one.
func TestHunks(t *testing.T) {
	var a []string
	for i := 1; i <= 40; i++ {
		a = append(a, fmt.Sprintf("line %d here", i))
	}
	b := append([]string(nil), a...)
	b[4], b[7], b[30] = "five", "eight", "thirty one"
	hs := Words(strings.Join(a, "\n"), strings.Join(b, "\n"))
	if len(hs) != 2 || hs[0].Line != 3 || hs[1].Line != 29 {
		t.Fatalf("%d hunks: %s", len(hs), show(hs))
	}
	// what stayed and what came is the new version, and nothing is lost
	var n strings.Builder
	for _, p := range hs[0].Parts {
		if p.Op != "del" {
			n.WriteString(p.Text)
		}
	}
	if want := strings.Join(b[2:10], "\n") + "\n"; n.String() != want {
		t.Errorf("got %q want %q", n.String(), want)
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{"| a \t  b |  ": "| a b |", "| - | -- | ------ |": "| - | -- | --- |", "✅  2027-01-02": "✅ 2027-01-02", "": "", " \t": ""} {
		if got := plain(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestBigRewriteIsQuick(t *testing.T) {
	var a, b strings.Builder
	for i := 0; i < 60000; i++ {
		fmt.Fprintf(&a, "w%d ", i)
		fmt.Fprintf(&b, "w%d ", i*7%60000)
		if i%12 == 0 {
			a.WriteByte('\n')
			b.WriteByte('\n')
		}
	}
	start := time.Now()
	Words(a.String(), b.String())
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %s", d)
	}
}
