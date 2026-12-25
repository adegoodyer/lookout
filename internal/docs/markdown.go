// Package docs reads the App Factory's docs - a README, a specification, acceptance tests, a roadmap and decision
// records - into what the board shows. Each doc is parsed into a syntax tree with goldmark (ADR 0007); each kind's
// parser finds its tables by their header cells, never by line position, and keeps what it can't read as a note with
// its line rather than dropping it or guessing.
package docs

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/text"
)

// Unreadable is a part of a doc lookout couldn't read: it is still in the rendered doc, and a check reports it.
type Unreadable struct {
	Line      int
	Why       string
	ADRStatus bool // it is a decision record's Status line, which has a check of its own
}

// section is a heading with its level, text and line.
type section struct {
	Level int
	Text  string
	Line  int
}

// table is a pipe table with the headings above it, its header cells (normalised) and its rows as written.
type table struct {
	Line   int
	Under  []section // the headings it sits under, outermost first
	Header []string
	Rows   []row
}

// row keeps each cell's markdown as written, so marks, code and links survive.
type row struct {
	Line  int
	Cells []string
}

// cell returns the i-th cell, or "" when the row is short.
func (r row) cell(i int) string {
	if i < 0 || i >= len(r.Cells) {
		return ""
	}
	return r.Cells[i]
}

// item is a list item's first line.
type item struct {
	Line  int
	Text  string
	Under []section
}

// parsed is a doc's headings, tables, list items and paragraphs in order.
type parsed struct {
	src        []byte
	starts     []int // the offset of each line's first byte
	sections   []section
	tables     []table
	items      []item
	paragraphs []item
	strays     []item // lines that look like table rows but aren't in a table - after a blank line, for one
}

var md = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

func parse(src []byte) *parsed {
	p := &parsed{src: src, starts: lineStarts(src)}
	doc := md.Parser().Parse(text.NewReader(src))
	var open []section // the heading path at this point
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Heading:
			s := section{Level: n.Level, Text: p.lineText(n), Line: p.lineOf(n)}
			s.Text = strings.TrimSpace(strings.TrimLeft(s.Text, "#"))
			for len(open) > 0 && open[len(open)-1].Level >= s.Level {
				open = open[:len(open)-1]
			}
			open = append(open, s)
			p.sections = append(p.sections, s)
		case *extast.Table:
			p.tables = append(p.tables, p.table(n, open))
		case *ast.List:
			for li := n.FirstChild(); li != nil; li = li.NextSibling() {
				if line := p.lineOf(li); line > 0 {
					p.items = append(p.items, item{Line: line, Text: p.rawLine(line), Under: copySections(open)})
				}
			}
		case *ast.Paragraph:
			if line := p.lineOf(n); line > 0 {
				p.paragraphs = append(p.paragraphs, item{Line: line, Text: p.rawLine(line), Under: copySections(open)})
			}
			// a blank line ends a table, so rows after one are a paragraph of pipes - GitHub shows them as text
			for i := 0; i < n.Lines().Len(); i++ {
				seg := n.Lines().At(i)
				if l := p.lineAt(seg.Start); strings.HasPrefix(strings.TrimSpace(p.rawLine(l)), "|") {
					p.strays = append(p.strays, item{Line: l, Text: p.rawLine(l), Under: copySections(open)})
				}
			}
		}
	}
	return p
}

func copySections(s []section) []section { return append([]section(nil), s...) }

func (p *parsed) table(t *extast.Table, under []section) table {
	out := table{Under: copySections(under)}
	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		line := p.lineOf(r)
		if line == 0 {
			continue
		}
		cells := splitRow(p.rawLine(line))
		if _, isHeader := r.(*extast.TableHeader); isHeader {
			out.Line = line
			for _, c := range cells {
				out.Header = append(out.Header, normalise(c))
			}
			continue
		}
		out.Rows = append(out.Rows, row{Line: line, Cells: cells})
	}
	return out
}

// lineOf is the 1-based line where a node's text starts, found from its own lines or its first text segment.
func (p *parsed) lineOf(n ast.Node) int {
	off := -1
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		off = n.Lines().At(0).Start
	}
	if off < 0 {
		_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			if t, ok := c.(*ast.Text); ok {
				off = t.Segment.Start
				return ast.WalkStop, nil
			}
			if c.Type() == ast.TypeBlock && c.Lines().Len() > 0 {
				off = c.Lines().At(0).Start
				return ast.WalkStop, nil
			}
			return ast.WalkContinue, nil
		})
	}
	if off < 0 {
		return 0
	}
	return p.lineAt(off)
}

// lineAt is the 1-based line holding a byte offset.
func (p *parsed) lineAt(off int) int {
	lo, hi := 0, len(p.starts)-1
	for lo < hi { // the last line starting at or before off
		mid := (lo + hi + 1) / 2
		if p.starts[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo + 1
}

func (p *parsed) rawLine(line int) string {
	if line < 1 || line > len(p.starts) {
		return ""
	}
	end := len(p.src)
	if line < len(p.starts) {
		end = p.starts[line] - 1
	}
	return strings.TrimRight(string(p.src[p.starts[line-1]:end]), "\r")
}

func (p *parsed) lineText(n ast.Node) string { return p.rawLine(p.lineOf(n)) }

// splitRow splits a pipe-table line into its cells as written: a pipe inside backticks or escaped doesn't split.
func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	if strings.HasSuffix(line, "|") && !strings.HasSuffix(line, "\\|") {
		line = line[:len(line)-1]
	}
	var cells []string
	var b strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line) && line[i+1] == '|':
			b.WriteByte('|')
			i++
		case c == '`':
			inCode = !inCode
			b.WriteByte(c)
		case c == '|' && !inCode:
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(cells, strings.TrimSpace(b.String()))
}

// normalise is a header cell for matching: lower case, no emphasis or extra space.
func normalise(s string) string {
	s = strings.NewReplacer("*", "", "_", " ", "`", "").Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(s), " ")
}

// col finds a header cell; -1 when there is none.
func (t table) col(names ...string) int {
	for i, h := range t.Header {
		for _, n := range names {
			if h == n {
				return i
			}
		}
	}
	return -1
}

var (
	isoDate   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	strike    = regexp.MustCompile(`~~.+?~~`)
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	boldSpan  = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdLink    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	htmlTag   = regexp.MustCompile(`<[^>]+>`)
	spaceRuns = regexp.MustCompile(`\s+`)
)

// plain is a cell's text without markdown: links keep their words, code its contents.
func plain(s string) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = codeSpan.ReplaceAllString(s, "$1")
	s = boldSpan.ReplaceAllString(s, "$1")
	s = htmlTag.ReplaceAllString(s, "")
	s = strings.NewReplacer("~~", "", "*", "").Replace(s)
	return strings.TrimSpace(spaceRuns.ReplaceAllString(s, " "))
}

func has(s, sub string) bool { return sub != "" && bytes.Contains([]byte(s), []byte(sub)) }
