package http

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func postSearch(s *Server, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/search", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

var resultHref = regexp.MustCompile(`(?s)<a [^>]*?href="(/p/[^"]+)"`)

func hrefs(body string) string {
	var out []string
	for _, m := range resultHref.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, "\n")
}

// The page without JavaScript and the palette give the same results in the same order (UAT 3.3), and each opens
// somewhere that exists.
func TestSearch(t *testing.T) {
	s, _ := pagesServer(t)
	for _, q := range []string{"sign", "ledger", "0002"} {
		page := get(t, s, "127.0.0.1:8080", "/search?q="+q)
		pal := postSearch(s, "q="+q)
		if page.Code != 200 || pal.Code != 200 {
			t.Fatalf("%s: %d and %d", q, page.Code, pal.Code)
		}
		a, b := hrefs(page.Body.String()), hrefs(pal.Body.String())
		if a == "" || a != b {
			t.Errorf("%s: the page gives\n%s\nand the palette\n%s", q, a, b)
		}
		for _, u := range strings.Split(a, "\n") {
			path, anchor, _ := strings.Cut(u, "#")
			w := get(t, s, "127.0.0.1:8080", path)
			if w.Code != 200 || (anchor != "" && !strings.Contains(w.Body.String(), `id="`+anchor+`"`)) {
				t.Errorf("%s: %s is %d or has no such place", q, u, w.Code)
			}
		}
	}
	if b := get(t, s, "127.0.0.1:8080", "/search?q=%3Cscript%3Ealert(1)%3C/script%3E").Body.String(); strings.Contains(b, "<script>alert") {
		t.Error("the query reached the page unescaped")
	}
}

func TestSearchTooLong(t *testing.T) {
	s, _ := pagesServer(t)
	w := postSearch(s, "q="+strings.Repeat("a", 5<<10))
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "too long") {
		t.Errorf("%d %q", w.Code, w.Body.String())
	}
}

// The first results are due within 100 ms of a pause in typing; real boards are timed by hand, this catches a slip.
func TestSearchIsQuick(t *testing.T) {
	s, _ := pagesServer(t)
	postSearch(s, "q=warm")
	start := time.Now()
	postSearch(s, "q=sign+in")
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("a search took %s", d)
	}
}
