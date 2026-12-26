package render

import (
	"slices"
	"strings"
	"testing"
)

// res is a resolver for tests: images under /img/, docs under /doc/, files on a made-up host.
type res struct{ noFiles bool }

func (res) Image(rel string) string { return "/img/" + rel }
func (res) Doc(rel, anchor string) string {
	if anchor != "" {
		return "/doc/" + rel + "#" + anchor
	}
	return "/doc/" + rel
}
func (r res) File(rel string) string {
	if r.noFiles {
		return ""
	}
	return "https://example.com/blob/" + rel
}

func render(t *testing.T, src string, r Resolver) Result {
	t.Helper()
	out, err := Render([]byte(src), "apps/ledger/docs/01-specification.md", r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// UAT N.3: script in a doc - a tag, an event handler, a javascript: link - never reaches the page.
func TestScriptRemoved(t *testing.T) {
	out := string(render(t, "# T\n\n<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n[click](javascript:alert(1))\n\n<a href=\"JaVaScRiPt:alert(1)\">x</a>\n\n<iframe src=\"https://example.com\"></iframe>\n\n<div style=\"background:url(x)\" onclick=\"alert(1)\">d</div>\n", res{}).HTML)
	for _, bad := range []string{"<script", "onerror", "javascript", "JaVaScRiPt", "alert(1)</", "<iframe", "onclick", "style="} {
		if strings.Contains(strings.ToLower(out), strings.ToLower(bad)) {
			t.Errorf("%q survived:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, ">click<") {
		t.Errorf("the link's words should stay as text:\n%s", out)
	}
}

// UAT 1.10: GitHub's light and dark pair becomes two images that follow overwatch's theme, served by overwatch.
func TestPicture(t *testing.T) {
	out := render(t, "<picture>\n  <source media=\"(prefers-color-scheme: dark)\" srcset=\"diagrams/arch-dark.svg\">\n  <img alt=\"The architecture\" src=\"diagrams/arch-light.svg\">\n</picture>\n", res{})
	h := string(out.HTML)
	for _, want := range []string{`<span class="themed">`, `src="/img/apps/ledger/docs/diagrams/arch-light.svg"`, `class="theme-light"`, `src="/img/apps/ledger/docs/diagrams/arch-dark.svg"`, `class="theme-dark"`, `alt="The architecture"`} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %s in:\n%s", want, h)
		}
	}
	if strings.Contains(h, "<picture") || strings.Contains(h, "<source") {
		t.Errorf("the picture element should be gone:\n%s", h)
	}
	if !slices.Equal(out.Images, []string{"apps/ledger/docs/diagrams/arch-light.svg", "apps/ledger/docs/diagrams/arch-dark.svg"}) {
		t.Errorf("images: %v", out.Images)
	}
}

func TestLinksAndImages(t *testing.T) {
	out := render(t, `See [the UAT](02-user-acceptance-tests.md#phase-1), [the factory](../../app-factory.md), [a script](../scripts/run.sh), [a site](https://example.org/x) and [here](#decisions).

![local](images/a.png) ![remote](https://example.org/b.png) ![escape](../../../../../etc/passwd.png)
`, res{})
	h := string(out.HTML)
	for _, want := range []string{
		`href="/doc/apps/ledger/docs/02-user-acceptance-tests.md#phase-1"`,
		`href="/doc/apps/app-factory.md"`,
		`href="https://example.com/blob/apps/ledger/scripts/run.sh"`,
		`href="https://example.org/x" rel="noopener noreferrer"`,
		`href="#decisions"`,
		`src="/img/apps/ledger/docs/images/a.png"`,
		`<span>remote</span>`, // another site's image would break the CSP
		`<span>escape</span>`, // a path out of the repo is no image
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %s in:\n%s", want, h)
		}
	}
	if !slices.Equal(out.Images, []string{"apps/ledger/docs/images/a.png"}) {
		t.Errorf("images: %v", out.Images)
	}
	// with no file pattern, a link to a file that isn't a doc reads as plain text
	h = string(render(t, "[a script](../scripts/run.sh)", res{noFiles: true}).HTML)
	if strings.Contains(h, "href") || !strings.Contains(h, "a script") {
		t.Errorf("no pattern: %s", h)
	}
}

func TestHeadingsAndTables(t *testing.T) {
	h := string(render(t, "## Open Questions\n\n| ✓ | # | Step |\n| - | - | ---- |\n| ✅ | 1.1 | **config** ~~old~~ |\n\n<details><summary>More</summary>\n\nhidden\n</details>\n", res{}).HTML)
	for _, want := range []string{`<h2 id="open-questions">`, "<table>", "<strong>config</strong>", "<del>old</del>", "<details>", "<summary>More</summary>"} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %s in:\n%s", want, h)
		}
	}
}

// UAT 1.11: open on GitHub at a line when the config names a pattern; nothing when it doesn't.
func TestFileLink(t *testing.T) {
	p := "https://example.com/you/example/blob/master/{path}#L{line}"
	if got := FileLink(p, "apps/ledger/docs/03-roadmap.md", 42); got != "https://example.com/you/example/blob/master/apps/ledger/docs/03-roadmap.md#L42" {
		t.Errorf("with a line: %s", got)
	}
	if got := FileLink(p, "apps/ledger/README.md", 0); got != "https://example.com/you/example/blob/master/apps/ledger/README.md" {
		t.Errorf("no line: %s", got)
	}
	if FileLink("", "x.md", 3) != "" {
		t.Error("no pattern means no link")
	}
}

func TestTableCellWidths(t *testing.T) {
	src := "| ✓ | # | Step |\n| - | - | - |\n| ✅ 2026-12-23 | **1.1** | a step of middling length |\n| ⬜ | 1.2 | " + strings.Repeat("long ", 30) + "|\n"
	r, err := Render([]byte(src), "docs/roadmap.md", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<td class="short">✅ 2026-12-23</td>`, `<td class="short"><strong>1.1</strong></td>`, `<td>a step of middling length</td>`, `<td class="long">long `} {
		if !strings.Contains(string(r.HTML), want) {
			t.Errorf("no %s in %s", want, r.HTML)
		}
	}
}
