package http

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/version"
)

// images allows the files a doc showed, in one checkout.
type images struct {
	root    string
	allowed map[string]bool
}

func (i images) Image(repo, checkout, rel string) (string, []string, bool) {
	if repo != "example" || checkout != "master" || !i.allowed[rel] {
		return "", nil, false
	}
	return i.root, nil, true
}

func imageServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	outside := t.TempDir()
	for rel, body := range map[string]string{
		"docs/a.png":       "\x89PNG fake",
		"docs/arch.svg":    `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"docs/notes.md":    "not an image",
		"docs/unshown.png": "\x89PNG",
	} {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.png"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(root, "docs/link.png")); err != nil {
		t.Fatal(err)
	}
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	imgs := images{root: root, allowed: map[string]bool{"docs/a.png": true, "docs/arch.svg": true, "docs/link.png": true, "docs/notes.md": true, "../outside.png": true}}
	s, err := New(Options{Version: version.Info{Release: "test", Commit: "test"}, Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed, Images: imgs, Web: testWeb(t), Boards: emptyBoard()})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestImage(t *testing.T) {
	s, _ := imageServer(t)
	w := get(t, s, "localhost:8686", "/img/example/master/docs/a.png")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG fake" {
		t.Errorf("a shown image: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}

// UAT N.6: an SVG with a script is served under a sandboxing CSP, so opening its URL runs nothing.
func TestSVGSandboxed(t *testing.T) {
	s, _ := imageServer(t)
	w := get(t, s, "localhost:8686", "/img/example/master/docs/arch.svg")
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("svg: %d %q %q", w.Code, w.Header().Get("Content-Type"), csp)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff is missing")
	}
}

// UAT N.4 (serving): only images a doc shows, never a path out of the repo, a link to a file outside it or a non-image.
func TestImageRefused(t *testing.T) {
	s, _ := imageServer(t)
	for _, p := range []string{
		"/img/example/master/docs/unshown.png",       // in the repo, but no doc shows it
		"/img/example/master/docs/link.png",          // shown, but a link to a file outside the repo
		"/img/example/master/docs/notes.md",          // not an image type
		"/img/example/master/..%2Foutside.png",       // climbs out
		"/img/example/master/docs/../../outside.png", // climbs out
		"/img/other/master/docs/a.png",               // another repo
		"/img/example/feature-x/docs/a.png",          // another checkout
	} {
		r := httptest.NewRequest(http.MethodGet, p, nil)
		r.Host = "localhost:8686"
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code == 200 {
			t.Errorf("%s served: %q", p, w.Body.String())
		}
	}
}
