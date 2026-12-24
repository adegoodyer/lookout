package docs

import (
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Heading is a heading of a doc and its anchor on the rendered page.
type Heading struct {
	Level  int
	Text   string
	Anchor string
	Line   int
}

// mdIDs reads a doc the way package render does, so each heading gets the anchor its rendered page has.
var mdIDs = goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()))

// Headings lists every heading in order.
func Headings(src []byte) []Heading {
	p := &parsed{src: src, starts: lineStarts(src)}
	var out []Heading
	_ = ast.Walk(mdIDs.Parser().Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		e := Heading{Level: h.Level, Line: p.lineOf(h)}
		if e.Line > 0 {
			e.Text = plain(strings.TrimSpace(strings.Trim(strings.TrimSpace(p.rawLine(e.Line)), "#")))
		}
		if id, ok := h.AttributeString("id"); ok {
			if b, ok := id.([]byte); ok {
				e.Anchor = string(b)
			}
		}
		if e.Text != "" {
			out = append(out, e)
		}
		return ast.WalkSkipChildren, nil
	})
	return out
}

func lineStarts(src []byte) []int {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// anchors names each step, criterion or question for the project page's links: by its id, or its line when it has
// none, with a number after a repeated id so each can still be opened.
func anchors(kind string) func(id string, line int) string {
	seen := map[string]int{}
	return func(id string, line int) string {
		a := kind + "-" + slugDots(id)
		if id == "" {
			a = kind + "-line-" + strconv.Itoa(line)
		}
		seen[a]++
		if n := seen[a]; n > 1 {
			a += "-again-" + strconv.Itoa(n)
		}
		return a
	}
}

func slugDots(s string) string {
	parts := strings.Split(s, ".")
	for i := range parts {
		parts[i] = slug(parts[i])
	}
	return strings.Join(parts, ".")
}
