package http

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/version"
	"github.com/adegoodyer/overwatch/web"
)

func newServer(t *testing.T, fsys fs.FS) (*Server, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	allowed, err := hosts.Parse(hosts.DefaultAllowed)
	if err != nil {
		t.Fatal(err)
	}
	if fsys == nil {
		fsys = testWeb(t)
	}
	s, err := New(Options{Version: version.Info{Release: "v0.0.0-test", Commit: "1a2b3c4d"}, Log: slog.New(slog.NewJSONHandler(&logs, nil)), AllowedHosts: allowed, Web: fsys, Boards: emptyBoard()})
	if err != nil {
		t.Fatal(err)
	}
	return s, &logs
}

func get(t *testing.T, s *Server, host, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = host
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

// UAT 0.7 (the app's half): the App Factory endpoints and the empty page with its footer.
func TestEndpoints(t *testing.T) {
	s, _ := newServer(t, nil)
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/", "Overwatch · v0.0.0-test · build 1a2b3c4d", 200},
		{"/about", "What it reads", 200},
		{"/healthz", "ok", 200},
		{"/readyz", "ok", 200},
		{"/settings", "Text size", 200},
		{"/static/dist/app.test.css", "body{}", 200},
		{"/static/dist/manifest.json", "", 404},
		{"/static/", "", 404},
		{"/robots.txt", "Disallow: /", 200},
		{"/nope", "Not found", 404},
	} {
		w := get(t, s, "127.0.0.1:8686", tc.path)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("%s: %d %q", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestVersion(t *testing.T) {
	s, _ := newServer(t, nil)
	w := get(t, s, "localhost:8686", "/version")
	var v version.Info
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Release != "v0.0.0-test" || v.Commit != "1a2b3c4d" {
		t.Fatalf("%q, %v", w.Body.String(), err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("/version must not be cached")
	}
}

func TestReadyzDuringShutdown(t *testing.T) {
	s, _ := newServer(t, nil)
	s.ShutDown()
	if w := get(t, s, "localhost:8686", "/readyz"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz while shutting down: %d", w.Code)
	}
	if w := get(t, s, "localhost:8686", "/healthz"); w.Code != http.StatusOK {
		t.Errorf("healthz while shutting down: %d", w.Code)
	}
}

func TestMetrics(t *testing.T) {
	s, _ := newServer(t, nil)
	get(t, s, "localhost:8686", "/healthz")
	body := get(t, s, "localhost:8686", "/metrics").Body.String()
	for _, want := range []string{
		`overwatch_build_info{commit="1a2b3c4d",version="v0.0.0-test"} 1`,
		`overwatch_http_requests_total{code="200",method="GET",route="GET /healthz"} 1`,
		`go_goroutines`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %s", want)
		}
	}
}

// UAT X.2: the security headers are on every response, a 404 included.
func TestSecurityHeaders(t *testing.T) {
	s, _ := newServer(t, nil)
	for _, path := range []string{"/", "/healthz", "/nope", "/static/dist/app.test.css"} {
		h := get(t, s, "127.0.0.1:8686", path).Header()
		for name, want := range map[string]string{
			"X-Frame-Options":        "DENY",
			"X-Content-Type-Options": "nosniff",
			"Referrer-Policy":        "same-origin",
			"X-Robots-Tag":           "noindex",
		} {
			if got := h.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
		if csp := h.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP %q", path, csp)
		}
	}
}

// UAT N.1: DNS rebinding - a request under another site's name is refused before any handler runs.
func TestForeignHostRefused(t *testing.T) {
	s, logs := newServer(t, nil)
	for _, host := range []string{"evil.example", "evil.example:8686", "192.168.1.10:8686", ""} {
		w := get(t, s, host, "/version")
		if w.Code != http.StatusMisdirectedRequest || strings.Contains(w.Body.String(), "1a2b3c4d") {
			t.Errorf("Host %q: %d %q", host, w.Code, w.Body.String())
		}
	}
	if strings.Contains(logs.String(), "evil.example") {
		t.Error("the refused host name was logged")
	}
}

// UAT X.1: every layout is rendered and each inline script in it is allowed by a hash in the CSP header.
func TestInlineScriptsHashed(t *testing.T) {
	s, _ := newServer(t, nil)
	w := get(t, s, "localhost:8686", "/")
	scripts := inlineScripts(w.Body.String())
	if len(scripts) == 0 {
		t.Fatal("the layout has no inline script to check - the theme script is expected")
	}
	csp := w.Header().Get("Content-Security-Policy")
	for _, sc := range scripts {
		if !strings.Contains(csp, cspHash(sc)) {
			t.Errorf("inline script not in the CSP: %.60s", sc)
		}
	}
	// and every template's scripts, not just the ones this page happens to render
	hashes, err := scriptHashes(web.FS, "templates")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hashes {
		if !strings.Contains(csp, h) {
			t.Errorf("template script %s missing from the CSP", h)
		}
	}
}

func TestTemplateActionInScriptRefused(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/layout.html":     {Data: []byte(`{{define "layout"}}<script>var v = "{{.Title}}";</script>{{template "content" .}}{{end}}`)},
		"templates/index.html":      {Data: []byte(`{{define "content"}}x{{end}}`)},
		"static/dist/manifest.json": {Data: []byte(`{"app.css": "app.test.css", "app.js": "app.test.js", "map.js": "map.test.js"}`)},
		"static/dist/app.test.css":  {Data: []byte(`body{}`)},
		"static/dist/app.test.js":   {Data: []byte(`void 0`)},
		"static/dist/map.test.js":   {Data: []byte(`void 0`)},
	}
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	if _, err := New(Options{Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed, Web: fsys, Boards: emptyBoard()}); err == nil || !strings.Contains(err.Error(), "template action") {
		t.Error("an inline script with a template action must stop the start")
	}
}

// UAT X.3 (so far): request logs carry the route and status, never the query.
func TestLogsHoldNoQuery(t *testing.T) {
	s, logs := newServer(t, nil)
	get(t, s, "localhost:8686", "/?q=secret-search-text")
	if strings.Contains(logs.String(), "secret-search-text") {
		t.Error("the query reached the log")
	}
}

// testWeb is web.FS with a stand-in build, so the tests need neither cmd/build nor its Tailwind download
func testWeb(t *testing.T) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	err := fs.WalkDir(web.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(p, "static/dist/") {
			return err
		}
		b, err := fs.ReadFile(web.FS, p)
		m[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	m["static/dist/manifest.json"] = &fstest.MapFile{Data: []byte(`{"app.css": "app.test.css", "app.js": "app.test.js", "map.js": "map.test.js"}`)}
	m["static/dist/app.test.css"] = &fstest.MapFile{Data: []byte("body{}")}
	m["static/dist/app.test.js"] = &fstest.MapFile{Data: []byte("void 0")}
	m["static/dist/map.test.js"] = &fstest.MapFile{Data: []byte("void 0")}
	return m
}

// a build without its manifest fails at start, saying how to fix it - never a page with broken styles
func TestMissingBuild(t *testing.T) {
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	fsys := fstest.MapFS{
		"templates/layout.html": {Data: []byte(`{{define "layout"}}{{template "content" .}}{{end}}`)},
		"templates/index.html":  {Data: []byte(`{{define "content"}}x{{end}}`)},
	}
	if _, err := New(Options{Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed, Web: fsys, Boards: emptyBoard()}); err == nil || !strings.Contains(err.Error(), "task assets") {
		t.Errorf("want a missing-build error naming task assets: %v", err)
	}
}

// UAT 1.14 (the server's half): Settings offers theme, text size and font, and the layout applies the stored choice
// before first paint with a script the CSP allows by its hash
func TestSettingsAndNoFlash(t *testing.T) {
	s, _ := newServer(t, nil)
	w := get(t, s, "localhost:8686", "/settings")
	body := w.Body.String()
	for _, want := range []string{`data-setting="theme"`, `data-setting="size"`, `data-setting="font"`, `data-action="reset"`, `localStorage.getItem("overwatch.settings")`, `/static/dist/app.test.css`} {
		if !strings.Contains(body, want) {
			t.Errorf("settings lacks %s", want)
		}
	}
	for _, sc := range inlineScripts(body) {
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), cspHash(sc)) {
			t.Error("the theme script isn't allowed by the CSP")
		}
	}
}

// boards hands the pages a fixed board
type boards struct{ b *board.Board }

func (b boards) Current() *board.Board                { return b.b }
func (b boards) Seq() uint64                          { return 0 }
func (b boards) Events() []board.Event                { return nil }
func (b boards) Notice() string                       { return "" }
func (b boards) Subscribe() (<-chan struct{}, func()) { return nil, func() {} }
func (b boards) Counts() (uint64, uint64)             { return 0, 0 }
func (b boards) KeepDays() (int, bool)                { return 0, false }
func (b boards) SetKeepDays(int) error                { return nil }

func emptyBoard() boards { return boards{b: &board.Board{Built: time.Now()}} }
