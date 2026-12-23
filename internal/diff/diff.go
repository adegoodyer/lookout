// Package diff compares two versions of a doc word by word, for the page that shows what a worktree changed.
package diff

import (
	"regexp"
	"strings"
	"time"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// Part is a run of text that stayed, went or came.
type Part struct {
	Op   string // "same", "del" or "ins"
	Text string
}

// Hunk is one place that changed, with a little of what surrounds it.
type Hunk struct {
	Line  int // where it starts in the new version
	Parts []Part
}

// around is how many unchanged lines a hunk shows on each side.
const around = 2

// mostText is the longest run, in bytes, compared word by word. A longer one is a rewrite, where matching up stray words is slow
// and says nothing.
const mostText = 48 << 10

// plain is a text without what lining up a table changes: runs of spaces, and the dashes under its headings.
// Rewriting one row of a table moves the padding of every other, which isn't a change worth showing. It runs on every
// line, so it scans rather than using a pattern.
func plain(s string) string {
	s = strings.TrimSpace(s)
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		c, n := s[i], 1
		if c == '\t' {
			c = ' '
		}
		if c == ' ' || c == '-' {
			for i+n < len(s) && (s[i+n] == c || c == ' ' && s[i+n] == '\t') {
				n++
			}
		}
		switch {
		case c == '-' && n >= 3:
			out = append(out, "---"...)
		case c == '-':
			out = append(out, s[i:i+n]...)
		default:
			out = append(out, c)
		}
		i += n
	}
	return string(out)
}

var word = regexp.MustCompile(`\n|[ \t]+|[\p{L}\p{N}_]+|.`)

// span is a run of lines, by index, in the old and new versions.
type span struct{ a0, a1, b0, b1 int }

// Words compares two texts. No hunks means nothing changed but padding.
func Words(from, to string) []Hunk {
	a, b := lines(from), lines(to)
	var changed []span
	i, j := 0, 0
	for _, d := range compare(a, b, plain) {
		n := len([]rune(d.Text))
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			i, j = i+n, j+n
			continue
		case diffmatchpatch.DiffDelete:
			changed = grow(changed, span{i, i + n, j, j})
			i += n
		case diffmatchpatch.DiffInsert:
			changed = grow(changed, span{i, i, j, j + n})
			j += n
		}
	}
	var out []Hunk
	for k := 0; k < len(changed); k++ {
		c := changed[k]
		start := max(c.b0-around, 0)
		h := Hunk{Line: start + 1}
		h.add("same", strings.Join(b[start:c.b0], ""))
		for {
			h.words(strings.Join(a[c.a0:c.a1], ""), strings.Join(b[c.b0:c.b1], ""))
			// the next change is close enough to share this hunk
			if k+1 < len(changed) && changed[k+1].b0-c.b1 <= 2*around {
				next := changed[k+1]
				h.add("same", strings.Join(b[c.b1:next.b0], ""))
				c, k = next, k+1
				continue
			}
			break
		}
		h.add("same", strings.Join(b[c.b1:min(c.b1+around, len(b))], ""))
		out = append(out, h)
	}
	return out
}

// grow adds a span, joining it to the last when they touch: a removal and the addition that replaces it.
func grow(s []span, n span) []span {
	if k := len(s) - 1; k >= 0 && s[k].a1 == n.a0 && s[k].b1 == n.b0 {
		s[k].a1, s[k].b1 = n.a1, n.b1
		return s
	}
	return append(s, n)
}

func (h *Hunk) words(from, to string) {
	if max(len(from), len(to)) > mostText {
		h.add("del", from)
		h.add("ins", to)
		return
	}
	a, b := word.FindAllString(from, -1), word.FindAllString(to, -1)
	same := func(s string) string {
		if s == "\n" {
			return s
		}
		if t := plain(s); t != "" {
			return t
		}
		return " "
	}
	i, j := 0, 0
	for _, d := range compare(a, b, same) {
		n := len([]rune(d.Text))
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			h.add("same", strings.Join(b[j:j+n], ""))
			i, j = i+n, j+n
		case diffmatchpatch.DiffDelete:
			h.add("del", strings.Join(a[i:i+n], ""))
			i += n
		case diffmatchpatch.DiffInsert:
			h.add("ins", strings.Join(b[j:j+n], ""))
			j += n
		}
	}
}

func (h *Hunk) add(op, text string) {
	if text == "" {
		return
	}
	if k := len(h.Parts) - 1; k >= 0 && h.Parts[k].Op == op {
		h.Parts[k].Text += text
		return
	}
	h.Parts = append(h.Parts, Part{op, text})
}

// compare finds what differs between two lists. Each different item becomes one character, so the library's character
// comparison compares items; a diff's text then counts them.
func compare(a, b []string, key func(string) string) []diffmatchpatch.Diff {
	seen := map[string]rune{}
	code := func(items []string) []rune {
		out := make([]rune, len(items))
		for i, s := range items {
			k := key(s)
			r, ok := seen[k]
			if !ok {
				r = rune(len(seen) + 1) //nolint:gosec // docs are capped at far fewer items than there are characters
				if r >= 0xD800 {
					r += 0x800 // the surrogates aren't characters
				}
				seen[k] = r
			}
			out[i] = r
		}
		return out
	}
	x, y := code(a), code(b)
	m := diffmatchpatch.New()
	m.DiffTimeout = 300 * time.Millisecond // a rougher answer beats a slow page
	return m.DiffCleanupSemantic(m.DiffMainRunes(x, y, false))
}

func lines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n" // so that adding a line after the last doesn't change the last
	}
	return strings.SplitAfter(strings.TrimSuffix(s, "\n"), "\n")
}
