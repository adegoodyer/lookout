// Package http is overwatch's web server: pages, static assets, health, version and metrics, behind the Host guard,
// the security headers and the metrics and logging middleware.
package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/boardsync"
	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
	"github.com/adegoodyer/overwatch/internal/version"
	"github.com/adegoodyer/overwatch/web"
)

// Options are what the server needs from its caller.
type Options struct {
	Version      version.Info
	Log          *slog.Logger
	AllowedHosts hosts.List
	Footer       string
	Token        string                  // the access token; empty means none is asked for
	Boards       Boards                  // the board the pages show
	Images       Images                  // the images docs show - nil serves none
	LinkLabel    func(url string) string // what the site a link to a file goes to is called; nil goes by its host
	Statuses     []string                // the vocabulary's statuses, in order, for sorting
	Yours        string                  // the word that marks a step as the reader's own
	RepoInfo     []RepoInfo              // the config's repos, for About
	Targets      []TargetInfo            // the config's sync targets, for About
	Sync         Syncs                   // the board-sync service - nil when no target is configured
	Sessions     Sessions                // the running sessions - nil when no directory is configured
	Prompts      Prompts                 // the permission prompts to answer - nil leaves them to Claude Code
	Web          fs.FS                   // templates and static files - web.FS when nil
}

// site names where a link to a file goes, for "Open on GitHub".
func (o Options) site(url string) string {
	if o.LinkLabel != nil {
		return o.LinkLabel(url)
	}
	return repoconfig.HostLabel(url)
}

// Server is the app's handler plus the shutdown state /readyz reports.
type Server struct {
	opts         Options
	pages        map[string]*template.Template // each page with the layout
	csp          string
	auth         *auth  // nil when no token is set
	csrf         string // the per-start token every form carries
	handler      http.Handler
	boot         string // this run of the server, part of every live position
	shuttingDown atomic.Bool
	stopped      chan struct{} // closed at shutdown, which ends the live streams
	stopOnce     sync.Once
	found        index

	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	clients  prometheus.Gauge
}

// New parses the embedded templates, computes the CSP from their inline scripts and builds the routes. It fails
// rather than serve a page the CSP would break.
func New(o Options) (*Server, error) {
	if o.Log == nil || len(o.AllowedHosts) == 0 || o.Boards == nil {
		return nil, errors.New("http: no logger, allowed hosts or board")
	}
	if o.Prompts != nil && o.Token == "" {
		return nil, errors.New("http: answering permission prompts needs an access token")
	}
	if o.Web == nil {
		o.Web = web.FS
	}
	a, err := loadAssets(o.Web)
	if err != nil {
		return nil, err
	}
	pages, err := parsePages(o.Web, template.FuncMap{"asset": a.path, "site": o.site})
	if err != nil {
		return nil, err
	}
	hashes, err := scriptHashes(o.Web, "templates")
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(o.Web, "static")
	if err != nil {
		return nil, err
	}

	s := &Server{opts: o, pages: pages, csp: contentSecurityPolicy(hashes), auth: newAuth(o.Token), csrf: newCSRF(),
		boot: newBoot(), stopped: make(chan struct{})}
	reg := s.metrics()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /steps", s.yours)
	mux.HandleFunc("GET /projects", s.index)
	mux.HandleFunc("GET /p/{repo}/{project}", s.project)
	mux.HandleFunc("GET /p/{repo}/{project}/decisions", s.decisions)
	mux.HandleFunc("GET /p/{repo}/{project}/doc/{key}", s.doc)
	mux.HandleFunc("GET /p/{repo}/{project}/phases", s.projectList)
	mux.HandleFunc("GET /p/{repo}/{project}/phases/map", s.projectMap)
	mux.HandleFunc("GET /p/{repo}/{project}/graph.json", s.projectGraph)
	if o.Sync != nil {
		mux.HandleFunc("POST /p/{repo}/{project}/bind", s.syncAction(boardsync.Export))
		mux.HandleFunc("POST /p/{repo}/{project}/sync", s.syncAction(boardsync.Sync))
		mux.HandleFunc("POST /p/{repo}/{project}/unbind", s.syncAction(boardsync.Unbind))
	}
	mux.HandleFunc("GET /roadmaps", s.roadmaps)
	mux.HandleFunc("GET /roadmaps/{repo}/{project}", s.roadmaps)
	mux.HandleFunc("GET /phases", s.portfolioList)
	mux.HandleFunc("GET /phases/map", s.portfolioMap)
	mux.HandleFunc("GET /graph.json", s.portfolioGraph)
	mux.HandleFunc("GET /worktrees", s.worktrees)
	mux.HandleFunc("GET /activity", s.activity)
	mux.Handle("GET /yours", http.RedirectHandler("/steps", http.StatusMovedPermanently)) // where it was up to v0.6
	// where the map and the list were up to v0.7
	for old, now := range map[string]string{"map": "phases/map", "list": "phases"} {
		mux.HandleFunc("GET /"+old, movedTo(old, now))
		mux.HandleFunc("GET /p/{repo}/{project}/"+old, movedTo(old, now))
	}
	mux.HandleFunc("GET /search", s.searchPage)
	mux.HandleFunc("POST /search", s.searchResults)
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("GET /about", s.about)
	mux.HandleFunc("GET /settings", s.settings)
	mux.HandleFunc("POST /settings/activity", s.keepActivity)
	if o.Sessions != nil {
		mux.HandleFunc("POST /sessions/{id}/dismiss", s.dismiss)
	}
	if o.Prompts != nil {
		mux.HandleFunc("POST /prompts/{id}", s.answer)
	}
	mux.HandleFunc("GET /signin", s.signinForm)
	mux.HandleFunc("POST /signin", s.signin)
	mux.HandleFunc("POST /signout", s.signout)
	mux.HandleFunc("/", s.notFound)
	mux.Handle("GET /static/", staticFiles(static))
	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("GET /img/{repo}/{checkout}/{path...}", s.image)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /version", s.version)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))

	// the Host guard is outermost: a rebinding request is refused before any handler or header logic runs
	s.handler = s.guardHost(s.observe(s.headers(s.checkPost(s.requireToken(mux)))))
	return s, nil
}

// Handler is the root handler, middleware included.
func (s *Server) Handler() http.Handler { return s.handler }

// ShutDown makes /readyz answer 503 and ends the live streams, which would otherwise hold http.Server.Shutdown up
// while it finishes the requests in flight.
func (s *Server) ShutDown() {
	s.shuttingDown.Store(true)
	s.stopOnce.Do(func() { close(s.stopped) })
}

func (s *Server) metrics() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	s.requests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "overwatch_http_requests_total", Help: "Requests by route, method and status code.",
	}, []string{"route", "method", "code"})
	s.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "overwatch_http_request_duration_seconds", Help: "Request duration by route.", Buckets: prometheus.DefBuckets,
	}, []string{"route"})
	build := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "overwatch_build_info", Help: "The running build - always 1.",
	}, []string{"version", "commit"})
	build.WithLabelValues(s.opts.Version.Release, s.opts.Version.Commit).Set(1)
	s.clients = prometheus.NewGauge(prometheus.GaugeOpts{Name: "overwatch_sse_clients", Help: "Pages connected to the live stream."})
	gauge := func(name, help string, f func(*board.Board) float64) {
		reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 { return f(s.opts.Boards.Current()) }))
	}
	gauge("overwatch_projects", "Projects on the board.", func(b *board.Board) float64 { return float64(len(b.Projects)) })
	gauge("overwatch_checkouts", "Checkouts read: main checkouts and worktrees.", func(b *board.Board) float64 { return float64(len(b.Checkouts)) })
	gauge("overwatch_parse_duration_seconds", "How long the last read of every repo took.", func(b *board.Board) float64 { return b.Took.Seconds() })
	gauge("overwatch_unreadable", "Parts of docs Overwatch couldn't read, in each project's default version.", func(b *board.Board) float64 {
		n := 0
		for _, p := range b.Projects {
			if v := p.Default(); v != nil {
				n += v.Summary.Unreadable
			}
		}
		return float64(n)
	})
	reg.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "overwatch_watch_events_total", Help: "File events received."},
			func() float64 { n, _ := s.opts.Boards.Counts(); return float64(n) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "overwatch_poll_scans_total", Help: "Reads made by polling rather than by a file event."},
			func() float64 { _, n := s.opts.Boards.Counts(); return float64(n) }))
	if s.opts.Sync != nil {
		reg.MustRegister(s.opts.Sync.Metrics())
	}
	reg.MustRegister(s.requests, s.duration, s.clients, build, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return reg
}

type page struct {
	Title   string
	Count   int // how many things wait for the reader, before the title
	Footer  string
	Version version.Info
	Data    any
	CSRF    string // for every form
	Polls   bool   // changes are found by looking rather than by file events
	Live    string // where the board was when a live page was made; empty for a page that never changes
	Canvas  bool   // the page is a map that fills the window: no footer, no scrolling
	Runs    bool   // the home page is the running sessions
	Auth    bool   // a token is asked for, so there is a sign-out
}

func (s *Server) page(title string) page {
	return page{Title: title, Footer: s.opts.Footer, Version: s.opts.Version, CSRF: s.csrf, Runs: s.opts.Sessions != nil, Auth: s.auth != nil}
}

// livePage is a page that keeps itself up to date. It must be made before the board is read: a change in between then
// shows as one refresh too many, never one too few.
func (s *Server) livePage(title string) page {
	p := s.page(title)
	p.Live = s.position()
	p.Polls = s.opts.Boards.Notice() != ""
	return p
}

func (s *Server) settings(w http.ResponseWriter, _ *http.Request) {
	p := s.page("Settings")
	days, saved := s.opts.Boards.KeepDays()
	p.Data = struct {
		Days     int
		Saved    bool
		Choices  []int
		Sessions bool
	}{days, saved, board.KeepChoices, s.opts.Sessions != nil}
	s.render(w, "settings", p)
}

// keepActivity changes how long the activity is kept, for everyone who opens this Overwatch.
func (s *Server) keepActivity(w http.ResponseWriter, r *http.Request) {
	if !s.formOK(w, r) {
		return
	}
	days, err := strconv.Atoi(r.PostForm.Get("days"))
	if _, saved := s.opts.Boards.KeepDays(); err != nil || !saved || !slices.Contains(board.KeepChoices, days) {
		http.Error(w, "that isn't one of the choices", http.StatusBadRequest)
		return
	}
	if err := s.opts.Boards.SetKeepDays(days); err != nil {
		s.opts.Log.Error("the activity setting couldn't be saved", "error", err.Error())
		http.Error(w, "the setting couldn't be saved - see Overwatch's log", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/settings#activity", http.StatusSeeOther)
}

// parsePages parses each page template with the layout, as a set of its own - every page defines "content".
func parsePages(fsys fs.FS, funcs template.FuncMap) (map[string]*template.Template, error) {
	files, err := fs.Glob(fsys, "templates/*.html")
	if err != nil {
		return nil, err
	}
	// templates/_*.html are partials every page can use; they are never pages themselves
	partials, err := fs.Glob(fsys, "templates/_*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, f := range files {
		name := strings.TrimSuffix(path.Base(f), ".html")
		if name == "layout" || strings.HasPrefix(name, "_") {
			continue
		}
		t, err := template.New(name).Funcs(funcs).Funcs(helpers).ParseFS(fsys, append(append([]string{"templates/layout.html"}, partials...), f)...)
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

func (s *Server) render(w http.ResponseWriter, name string, p page) {
	s.renderStatus(w, http.StatusOK, name, p)
}

// renderStatus executes into a buffer first, so a template error is overwatch's 500 page rather than half a page.
func (s *Server) renderStatus(w http.ResponseWriter, status int, name string, p page) {
	var b bytes.Buffer
	t, ok := s.pages[name]
	err := errors.New("no page " + name)
	if ok {
		err = t.ExecuteTemplate(&b, "layout", p)
	}
	if err != nil {
		s.opts.Log.Error("render", "page", name, "error", err.Error())
		b.Reset()
		status = http.StatusInternalServerError
		e := s.page("Something went wrong")
		if t, ok := s.pages["error"]; !ok || t.ExecuteTemplate(&b, "layout", e) != nil {
			http.Error(w, "Something went wrong", status)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}

// healthz: the process is up. No dependencies - a health check must not fail because something else did.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	plain(w)
	_, _ = w.Write([]byte("ok\n"))
}

// readyz: ready for traffic and not shutting down.
func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	plain(w)
	if s.shuttingDown.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("shutting down\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.opts.Version)
}

func plain(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
}

// robots: overwatch is never meant to be indexed, wherever it ends up reachable.
func robots(w http.ResponseWriter, _ *http.Request) {
	plain(w)
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
}

// Images says which images overwatch may serve: only ones a rendered doc shows, so a request can't name any file in a
// repo (UAT N.4). It returns the checkout's root and the repo's exclude globs.
type Images interface {
	Image(repo, checkout, rel string) (root string, exclude []string, ok bool)
}

// imageTypes are the only files the image route serves, by extension.
var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml"}

// image serves an image a doc shows, read through the same rules as the docs. An SVG can hold script, which never runs
// in an <img> but would if its URL were opened, so it gets a sandboxing CSP of its own (UAT N.6).
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	ctype, known := imageTypes[strings.ToLower(path.Ext(rel))]
	if s.opts.Images == nil || !known {
		http.NotFound(w, r)
		return
	}
	root, exclude, ok := s.opts.Images.Image(r.PathValue("repo"), r.PathValue("checkout"), rel)
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := repos.ReadFile(root, rel, exclude)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	if ctype == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	}
	_, _ = w.Write(b)
}

// guardHost refuses any request whose Host header isn't on the allow-list (DNS rebinding - see package hosts).
func (s *Server) guardHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.opts.AllowedHosts.Allows(r.Host) {
			plain(w)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusMisdirectedRequest)
			_, _ = w.Write([]byte("Overwatch doesn't answer this host name - see OVERWATCH_ALLOWED_HOSTS\n"))
			s.opts.Log.Warn("request refused", "reason", "host not allowed", "status", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// headers sets the security headers on every response, errors included.
func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", s.csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r)
	})
}

// recorder keeps the status code for the metrics and the log line.
type recorder struct {
	http.ResponseWriter
	code int
}

// Unwrap lets the live stream reach the connection to flush it and lift its deadlines.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// observe counts and times each request by its route pattern and logs the route and status - never the query or
// anything from the body.
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		s.requests.WithLabelValues(route, r.Method, strconv.Itoa(rec.code)).Inc()
		if route != "GET /events" { // open for as long as the page is, which says nothing about speed
			s.duration.WithLabelValues(route).Observe(time.Since(start).Seconds())
		}
		s.opts.Log.Info("request", "route", route, "status", rec.code, "ms", time.Since(start).Milliseconds())
	})
}
