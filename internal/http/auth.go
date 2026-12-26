package http

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// cookieName holds a signed-in browser's session: a keyed hash of the token, never the token itself (UAT 1.13).
const cookieName = "overwatch_session"

// auth is the access token check, on when OVERWATCH_TOKEN_FILE is set: every request but health, the sign-in page and
// its stylesheet needs the session cookie, which only the right token gets.
type auth struct {
	token   []byte
	session string
}

func newAuth(token string) *auth {
	if token == "" {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("Overwatch session v1"))
	return &auth{token: []byte(token), session: base64.RawURLEncoding.EncodeToString(mac.Sum(nil))}
}

func (a *auth) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(a.session)) == 1
}

// newCSRF is the per-start token every form carries; a POST without it is refused.
func newCSRF() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("overwatch: no randomness for the CSRF token: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// open is what anyone may fetch: health for Docker's check, and the sign-in page with what it needs to draw.
func open(r *http.Request) bool {
	p := r.URL.Path
	return p == "/healthz" || p == "/readyz" || p == "/signin" || p == "/robots.txt" || strings.HasPrefix(p, "/static/")
}

// requireToken sends a browser without the session to the sign-in page and answers anything else 401.
func (s *Server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil || open(r) || s.auth.signedIn(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, "/signin?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
			return
		}
		plain(w)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("sign in first\n"))
	})
}

// checkPost refuses a POST that didn't come from a page overwatch served: its Origin (or, without one, its Referer)
// must be an allowed host. A page on another site can make the browser send a POST to 127.0.0.1, but not with this.
func (s *Server) checkPost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		from := r.Header.Get("Origin")
		if from == "" || from == "null" {
			from = r.Header.Get("Referer")
		}
		u, err := url.Parse(from)
		if from == "" || err != nil || u.Host == "" || !s.opts.AllowedHosts.Allows(u.Host) {
			plain(w)
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("refused: this form didn't come from overwatch\n"))
			s.opts.Log.Warn("request refused", "reason", "cross-site post", "route", r.URL.Path)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// formOK parses a small form and checks its CSRF token.
func (s *Server) formOK(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "the form is too large or malformed", http.StatusBadRequest)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(s.csrf)) != 1 {
		http.Error(w, "refused: the form is out of date - reload the page and try again", http.StatusForbidden)
		return false
	}
	return true
}

// safeNext is where to go after signing in: a path on this site, never another one (//evil.example).
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") || strings.HasPrefix(next, "/signin") {
		return "/"
	}
	return next
}

type signinPage struct {
	Next  string
	Wrong bool
}

func (s *Server) signinForm(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.auth.signedIn(r) {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	p := s.page("Sign in")
	p.Auth = false // nobody is signed in here, so there is nothing to sign out of
	p.Data = signinPage{Next: safeNext(r.URL.Query().Get("next"))}
	s.render(w, "signin", p)
}

func (s *Server) signin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !s.formOK(w, r) {
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	given := []byte(strings.TrimSpace(r.PostForm.Get("token")))
	if subtle.ConstantTimeCompare(given, s.auth.token) != 1 {
		time.Sleep(500 * time.Millisecond) // a wrong guess costs time; the token's length does the rest
		s.opts.Log.Warn("sign-in refused")
		p := s.page("Sign in")
		p.Auth = false
		p.Data = signinPage{Next: next, Wrong: true}
		s.renderStatus(w, http.StatusForbidden, "signin", p)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.auth.session, Path: "/", MaxAge: 30 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: overHTTPS(r)})
	s.opts.Log.Info("signed in")
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) signout(w http.ResponseWriter, r *http.Request) {
	if !s.formOK(w, r) {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: overHTTPS(r)})
	http.Redirect(w, r, "/signin", http.StatusSeeOther)
}

// overHTTPS is whether the browser reached overwatch over TLS - directly, or through a reverse proxy that says so - so
// the cookie can be marked Secure.
func overHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
