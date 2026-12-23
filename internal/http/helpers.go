package http

import (
	"fmt"
	"html/template"
	"net/url"
	"time"
)

// helpers are the template functions the pages share.
var helpers = template.FuncMap{
	// pct is a whole-number percentage, 0 when there is nothing to count
	"pct": func(done, total int) int {
		if total == 0 {
			return 0
		}
		return done * 100 / total
	},
	// esc escapes one path segment of a URL
	"esc": url.PathEscape,
	// qesc escapes a query value
	"qesc": url.QueryEscape,
	// with builds a query string from pairs, leaving out empty values: with "repo" .Repo "sort" "status"
	"query": func(pairs ...string) template.URL {
		v := url.Values{}
		for i := 0; i+1 < len(pairs); i += 2 {
			if pairs[i+1] != "" {
				v.Set(pairs[i], pairs[i+1])
			}
		}
		if len(v) == 0 {
			return "/"
		}
		return template.URL("/?" + v.Encode()) //nolint:gosec // built from url.Values, so it is a plain query
	},
	// when is a moment as a <time> the page script puts in the reader's own time zone; UTC until it does
	"when": func(t time.Time) template.HTML {
		if t.IsZero() {
			return "-"
		}
		u := t.UTC()
		return template.HTML(`<time datetime="` + u.Format(time.RFC3339) + `">` + u.Format("2 Jan 15:04") + ` UTC</time>`) //nolint:gosec // only digits and month names
	},
	"add": func(a, b int) int { return a + b },
	// phaseid is a phase's id as the doc wrote it (0, 1a, D, X) - "" for one lookout made from a heading, which the
	// title already says
	"phaseid": func(id string) string {
		if len(id) > 4 {
			return ""
		}
		return id
	},
	"html": func(s string) template.HTML { return template.HTML(s) }, //nolint:gosec // only render's sanitised output is passed in
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	},
}
