package docs

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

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

// WithIDs gives a doc's headings the anchors GitHub would, so a link written for one works in the other.
func WithIDs() parser.ParseOption {
	return parser.WithContext(parser.NewContext(parser.WithIDs(&githubIDs{used: map[string]bool{}})))
}

// githubIDs makes anchors GitHub's way: the heading's words in lower case, punctuation dropped, spaces as hyphens and
// a number after a repeat.
type githubIDs struct{ used map[string]bool }

func (g *githubIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	base := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.Is(unicode.Mn, r), r == '_', r == '-':
			return unicode.ToLower(r)
		case r == ' ':
			return '-'
		}
		return -1
	}, strings.TrimSpace(plain(string(value))))
	if base == "" {
		base = "heading"
	}
	id := base
	for i := 1; g.used[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	g.used[id] = true
	return []byte(id)
}

func (g *githubIDs) Put(value []byte) { g.used[string(value)] = true }

// Headings lists every heading in order.
func Headings(src []byte) []Heading {
	src = Body(src)
	p := &parsed{src: src, starts: lineStarts(src)}
	var out []Heading
	_ = ast.Walk(mdIDs.Parser().Parse(text.NewReader(src), WithIDs()), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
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

var htmlAnchor = regexp.MustCompile(`(?i)<[a-z][^>]*\s(?:id|name)="([^"]+)"`)

// Anchors is every place in a doc a link can point at: its headings and any HTML anchor.
func Anchors(src []byte) map[string]bool {
	out := map[string]bool{}
	for _, h := range Headings(src) {
		out[h.Anchor] = true
	}
	for _, m := range htmlAnchor.FindAllSubmatch(src, -1) {
		out[string(m[1])] = true
	}
	return out
}

// Link is a link or image in a doc, as written.
type Link struct {
	To   string
	Line int
}

// Links lists a doc's links and images in order - not ones shown as code.
func Links(src []byte) []Link {
	src = Body(src)
	p := &parsed{src: src, starts: lineStarts(src)}
	var out []Link
	block := 0 // the line of the block a link with no text is in
	_ = ast.Walk(mdIDs.Parser().Parse(text.NewReader(src)), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		to := ""
		switch n := n.(type) {
		case *ast.Link:
			to = string(n.Destination)
		case *ast.Image:
			to = string(n.Destination)
		default:
			if n.Type() == ast.TypeBlock {
				if l := p.lineOf(n); l > 0 {
					block = l
				}
			}
			return ast.WalkContinue, nil
		}
		line := p.lineOf(n)
		if line == 0 {
			line = block
		}
		out = append(out, Link{To: to, Line: line})
		return ast.WalkContinue, nil
	})
	return out
}
