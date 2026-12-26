package http

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/version"
)

const testToken = "0123456789abcdef0123456789abcdef-test" // a made-up token for the sign-in tests - gitleaks:allow

func tokenServer(t *testing.T) (*Server, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	allowed, _ := hosts.Parse(hosts.DefaultAllowed + ",overwatch.lan:8686")
	s, err := New(Options{Version: version.Info{Release: "test", Commit: "test"}, Log: slog.New(slog.NewJSONHandler(&logs, nil)),
		AllowedHosts: allowed, Web: testWeb(t), Boards: emptyBoard(), Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	return s, &logs
}

func post(t *testing.T, s *Server, path, origin string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Host = "overwatch.lan:8686"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func getWith(t *testing.T, s *Server, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = "overwatch.lan:8686"
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

// UAT 1.13: with a token set, every page asks for it once; a wrong token is refused; the cookie is HttpOnly and
// SameSite=Strict and holds no plain token.
func TestTokenSignIn(t *testing.T) {
	s, logs := tokenServer(t)
	// asked for: a page sends the browser to sign in; health stays open for Docker's check
	w := getWith(t, s, "/about?x=1", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/signin?next=%2Fabout%3Fx%3D1" {
		t.Fatalf("a page without the cookie: %d %q", w.Code, w.Header().Get("Location"))
	}
	if strings.Contains(getWith(t, s, "/signin", nil).Body.String(), `action="/signout"`) {
		t.Error("the sign-in page offers a sign-out")
	}
	for _, p := range []string{"/healthz", "/readyz", "/signin", "/static/dist/app.test.css"} {
		if w := getWith(t, s, p, nil); w.Code != 200 {
			t.Errorf("%s should be open: %d", p, w.Code)
		}
	}
	if w := getWith(t, s, "/metrics", nil); w.Code == 200 {
		t.Error("metrics should need the token")
	}
	form := url.Values{"csrf": {s.csrf}, "next": {"/about?x=1"}}

	// a wrong token: refused, no cookie
	form.Set("token", "not-the-token-but-long-enough-000000")
	w = post(t, s, "/signin", "http://overwatch.lan:8686", form, nil)
	if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), "That token isn") {
		t.Fatalf("wrong token: %d %v", w.Code, w.Result().Cookies())
	}

	// the right token: a cookie that is HttpOnly, SameSite=Strict and not the token, and back to where it was
	form.Set("token", testToken)
	w = post(t, s, "/signin", "http://overwatch.lan:8686", form, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/about?x=1" {
		t.Fatalf("right token: %d %q", w.Code, w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: %v", cookies)
	}
	c := cookies[0]
	if c.Name != cookieName || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Value == "" || strings.Contains(c.Value, testToken) || strings.Contains(c.Value, "0123456789abcdef") {
		t.Errorf("cookie: %+v", c)
	}
	if w := getWith(t, s, "/about", c); w.Code != 200 {
		t.Errorf("signed in: %d", w.Code)
	}
	if strings.Contains(logs.String(), testToken) || strings.Contains(logs.String(), "not-the-token") {
		t.Error("a token reached the log")
	}

	// signing out clears the cookie
	w = post(t, s, "/signout", "http://overwatch.lan:8686", url.Values{"csrf": {s.csrf}}, c)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Errorf("sign out: %d %v", w.Code, w.Result().Cookies())
	}
}

// A POST from another site, or without the page's CSRF token, is refused - signed in or not.
func TestCrossSitePostRefused(t *testing.T) {
	s, _ := tokenServer(t)
	form := url.Values{"csrf": {s.csrf}, "token": {testToken}}
	for _, origin := range []string{"", "https://evil.example", "null", "http://127.0.0.1.evil.example"} {
		if w := post(t, s, "/signin", origin, form, nil); w.Code != http.StatusForbidden {
			t.Errorf("origin %q: %d", origin, w.Code)
		}
	}
	bad := url.Values{"csrf": {"stale"}, "token": {testToken}}
	if w := post(t, s, "/signin", "http://overwatch.lan:8686", bad, nil); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("a stale form: %d", w.Code)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{"/about": "/about", "/p/x/y?v=z": "/p/x/y?v=z", "//evil.example": "/", "https://evil.example": "/", `/\evil.example`: "/", "": "/", "/signin?next=/x": "/"} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// With no token, nothing asks for one: the sign-in page goes home.
func TestNoTokenNoSignIn(t *testing.T) {
	s, _ := newServer(t, nil)
	if w := get(t, s, "localhost:8686", "/about"); w.Code != 200 {
		t.Errorf("about without a token: %d", w.Code)
	}
	if w := get(t, s, "localhost:8686", "/signin"); w.Code != http.StatusSeeOther {
		t.Errorf("signin without a token: %d", w.Code)
	}
}

func httptestGet(s *Server, path string, cookie *http.Cookie) string {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = "overwatch.lan:8686"
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w.Body.String()
}
