// Package render turns a doc into HTML that is safe to show: goldmark renders the markdown, its links and images are
// resolved against the doc's place in the repo, GitHub's light and dark <picture> pairs follow overwatch's own theme, and
// bluemonday removes everything but a short allow-list - so a doc that holds script, written by an agent or pasted from
// somewhere, can't run it on the page (UAT N.3).
package render

import (
	"bytes"
	"html/template"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/adegoodyer/overwatch/internal/docs"
)

// Resolver turns repo-relative paths into URLs. Each returns "" when there is nowhere to link, and the link becomes
// plain text.
type Resolver interface {
	// Image is where overwatch serves an image the doc shows.
	Image(rel string) string
	// Doc is overwatch's page for another doc, with its anchor.
	Doc(rel, anchor string) string
	// File is where to open any other file - on GitHub, when the config names a pattern.
	File(rel string) string
}

// Result is a rendered doc and the images it may show - the only ones overwatch will serve.
type Result struct {
	HTML   template.HTML
	Images []string // repo-relative
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()), // raw HTML is kept here and cleaned by the policy below
)

// Render renders src, the doc at docRel (repo-relative, / separators).
func Render(src []byte, docRel string, res Resolver) (Result, error) {
	var out bytes.Buffer
	if err := md.Convert(docs.Body(src), &out, docs.WithIDs()); err != nil {
		return Result{}, err
	}
	nodes, err := html.ParseFragment(&out, &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return Result{}, err
	}
	w := &walker{dir: path.Dir(docRel), res: res, seen: map[string]bool{}}
	var b bytes.Buffer
	for _, n := range nodes {
		w.walk(n)
		if err := html.Render(&b, n); err != nil {
			return Result{}, err
		}
	}
	return Result{HTML: template.HTML(policy.SanitizeBytes(b.Bytes())), Images: w.images}, nil //nolint:gosec // sanitised by the policy just now
}

type walker struct {
	dir    string
	res    Resolver
	seen   map[string]bool
	images []string
}

func (w *walker) walk(n *html.Node) {
	if n.Type == html.ElementNode {
		switch n.DataAtom {
		case atom.Picture:
			w.picture(n)
			return
		case atom.Img:
			w.img(n)
		case atom.A:
			w.link(n)
		case atom.Td, atom.Th:
			w.cell(n)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.walk(c)
	}
}

// A cell this short stays on one line, so a date or a number is never split. A long one gets room to read in.
const (
	shortCell = 14
	longCell  = 80
)

func (w *walker) cell(n *html.Node) {
	switch l := utf8.RuneCountInString(strings.TrimSpace(text(n))); {
	case l <= shortCell:
		setAttr(n, "class", "short")
	case l > longCell:
		setAttr(n, "class", "long")
	}
}

func text(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(text(c))
	}
	return b.String()
}

// local resolves a link written in the doc to a repo-relative path; "" for another site, an anchor or a path that
// climbs out of the repo.
func (w *walker) local(ref string) (rel, anchor string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(ref, "//") {
		return "", "", false
	}
	if u.Path == "" {
		return "", u.Fragment, true
	}
	p := u.Path
	if !strings.HasPrefix(p, "/") {
		p = path.Join(w.dir, p)
	}
	p = strings.TrimPrefix(path.Clean(p), "/")
	if p == ".." || strings.HasPrefix(p, "../") || p == "." {
		return "", "", false
	}
	return p, u.Fragment, true
}

func (w *walker) image(src string) string {
	rel, _, ok := w.local(src)
	if !ok || rel == "" {
		return ""
	}
	u := w.res.Image(rel)
	if u != "" && !w.seen[rel] {
		w.seen[rel] = true
		w.images = append(w.images, rel)
	}
	return u
}

// img points a local image at overwatch's image route. Another site's image would break the CSP, so it becomes its
// alt text.
func (w *walker) img(n *html.Node) {
	src := attr(n, "src")
	if u := w.image(src); u != "" {
		setAttr(n, "src", u)
		return
	}
	alt := attr(n, "alt")
	n.Type, n.Data, n.DataAtom, n.Attr = html.ElementNode, "span", atom.Span, nil
	n.AppendChild(&html.Node{Type: html.TextNode, Data: alt})
}

var scheme = regexp.MustCompile(`^(?i)(https?|mailto):`)

// link resolves a relative link: another doc to overwatch's page for it, any other file to the File pattern. Links to
// other sites keep their URL and open without a referrer; anything else loses its href and reads as plain text.
func (w *walker) link(n *html.Node) {
	href := attr(n, "href")
	switch {
	case scheme.MatchString(href):
		setAttr(n, "rel", "noopener noreferrer")
		return
	case strings.HasPrefix(href, "#"):
		return
	}
	rel, anchor, ok := w.local(href)
	target := ""
	if ok && rel != "" {
		if strings.HasSuffix(strings.ToLower(rel), ".md") {
			target = w.res.Doc(rel, anchor)
		}
		if target == "" {
			target = w.res.File(rel)
		}
	}
	if target == "" {
		removeAttr(n, "href")
		return
	}
	setAttr(n, "href", target)
}

// picture turns GitHub's light and dark pair - <source media="(prefers-color-scheme: dark)" srcset> and <img> - into
// two images that follow overwatch's theme setting, which the browser's media query can't see.
func (w *walker) picture(n *html.Node) {
	var dark, light, alt string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.Source:
			if strings.Contains(attr(c, "media"), "dark") {
				dark = strings.Fields(attr(c, "srcset") + " ")[0]
			}
		case atom.Img:
			light, alt = attr(c, "src"), attr(c, "alt")
		}
	}
	lightURL, darkURL := w.image(light), w.image(dark)
	n.Data, n.DataAtom, n.Attr = "span", atom.Span, []html.Attribute{{Key: "class", Val: "themed"}}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		n.RemoveChild(c)
		c = next
	}
	if lightURL == "" {
		n.AppendChild(&html.Node{Type: html.TextNode, Data: alt})
		return
	}
	add := func(src, class string) {
		n.AppendChild(&html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img, Attr: []html.Attribute{
			{Key: "src", Val: src}, {Key: "alt", Val: alt}, {Key: "class", Val: class}}})
	}
	if darkURL == "" {
		add(lightURL, "")
		return
	}
	add(lightURL, "theme-light")
	add(darkURL, "theme-dark")
}

// policy is what a rendered doc may hold: markdown's own elements, the raw HTML the factory's docs use (pictures,
// details, aligned divs) and nothing that runs or loads from elsewhere.
var policy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowURLSchemes("http", "https", "mailto")
	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(true)
	p.AllowElements("p", "br", "hr", "em", "strong", "del", "s", "code", "pre", "blockquote", "kbd", "sup", "sub",
		"ul", "ol", "li", "table", "thead", "tbody", "tr", "details", "summary", "span", "div")
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[\p{L}\p{N}\p{Mn}_-]{1,200}$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("align").Matching(regexp.MustCompile(`^(left|center|right)$`)).OnElements("th", "td", "div", "p")
	p.AllowElements("th", "td")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(short|long)$`)).OnElements("th", "td")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("rel").Matching(regexp.MustCompile(`^noopener noreferrer$`)).OnElements("a")
	p.AllowElements("a")
	p.AllowAttrs("src", "alt").OnElements("img")
	p.AllowAttrs("width", "height").Matching(bluemonday.Integer).OnElements("img")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(theme-light|theme-dark)$`)).OnElements("img")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^themed$`)).OnElements("span")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	return p
}()

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func removeAttr(n *html.Node, key string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		if a.Key != key {
			out = append(out, a)
		}
	}
	n.Attr = out
}

// FileLink fills a links.file pattern with a repo-relative path and a line (0 leaves the line out); "" when the
// config names no pattern.
func FileLink(pattern, rel string, line int) string {
	if pattern == "" {
		return ""
	}
	u := strings.ReplaceAll(pattern, "{path}", rel)
	if line > 0 {
		return strings.ReplaceAll(u, "{line}", strconv.Itoa(line))
	}
	// no line: drop the fragment the {line} sits in, such as #L{line}
	if i := strings.Index(u, "{line}"); i >= 0 {
		if j := strings.LastIndex(u[:i], "#"); j >= 0 {
			return u[:j]
		}
		return strings.ReplaceAll(u, "{line}", "")
	}
	return u
}
