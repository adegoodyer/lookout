package http

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/overwatch/internal/boardsync"
)

type fakeSync struct {
	status boardsync.Status
	asked  []string
}

func (f *fakeSync) Status(string, string) []boardsync.Status { return []boardsync.Status{f.status} }
func (f *fakeSync) Ask(target, repo, project string, a boardsync.Action) bool {
	if target != "hub" {
		return false
	}
	f.asked = append(f.asked, string(a)+" "+repo+"/"+project)
	return true
}
func (f *fakeSync) Metrics() prometheus.Collector {
	return prometheus.NewCounter(prometheus.CounterOpts{Name: "overwatch_sync_runs_total", Help: "x"})
}

// syncServer is the pages' server, with a sync target.
func syncServer(t *testing.T, f *fakeSync) *Server {
	t.Helper()
	s, _ := pagesServer(t)
	o := s.opts
	o.Sync = f
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func postSync(s *Server, path, origin string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8686"+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func page200(t *testing.T, s *Server, path string) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8686"+path, nil))
	if w.Code != 200 {
		t.Fatalf("%s: %d", path, w.Code)
	}
	return w.Body.String()
}

// UAT 5.1: with no target there is no button, and no route behind one.
func TestNoSyncWithoutATarget(t *testing.T) {
	s, _ := pagesServer(t)
	if b := page200(t, s, "/p/example/ledger"); strings.Contains(b, "Board sync") || strings.Contains(b, "Export to") {
		t.Error("the page offers a sync")
	}
	if w := postSync(s, "/p/example/ledger/bind", "http://127.0.0.1:8686", url.Values{"csrf": {s.csrf}, "target": {"hub"}}); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("bind answered %d", w.Code)
	}
}

// UAT N.2: a form on another site, or one without this run's token, does nothing.
func TestSyncActionsRefuseOtherSites(t *testing.T) {
	f := &fakeSync{}
	s := syncServer(t, f)
	ok := url.Values{"csrf": {s.csrf}, "target": {"hub"}}
	const here = "http://127.0.0.1:8686"
	for _, action := range []string{"bind", "sync", "unbind"} {
		path := "/p/example/ledger/" + action
		for name, w := range map[string]*httptest.ResponseRecorder{
			"another origin": postSync(s, path, "https://evil.example", ok),
			"no origin":      postSync(s, path, "", ok),
			"no token":       postSync(s, path, here, url.Values{"target": {"hub"}}),
			"a wrong token":  postSync(s, path, here, url.Values{"csrf": {"x"}, "target": {"hub"}}),
		} {
			if w.Code != http.StatusForbidden {
				t.Errorf("%s, %s: %d", action, name, w.Code)
			}
		}
	}
	if len(f.asked) != 0 {
		t.Fatalf("asked %v", f.asked)
	}
	for _, action := range []string{"bind", "sync", "unbind"} {
		if w := postSync(s, "/p/example/ledger/"+action, here, ok); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/p/example/ledger#sync-h" {
			t.Errorf("%s: %d to %q", action, w.Code, w.Header().Get("Location"))
		}
	}
	if got := strings.Join(f.asked, ", "); got != "export example/ledger, sync example/ledger, unbind example/ledger" {
		t.Error(got)
	}
	if w := postSync(s, "/p/example/nothing/bind", here, ok); w.Code != http.StatusNotFound {
		t.Errorf("an unknown project: %d", w.Code)
	}
	if w := postSync(s, "/p/example/ledger/bind", here, url.Values{"csrf": {s.csrf}, "target": {"other"}}); w.Code != http.StatusNotFound {
		t.Errorf("an unknown target: %d", w.Code)
	}
}

func TestSyncPanel(t *testing.T) {
	at := time.Date(2027, 1, 4, 9, 5, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		st       boardsync.Status
		has, not []string
	}{
		"not exported": {boardsync.Status{Known: true}, []string{"Export to hub", "Not exported"}, []string{"Unbind", "Sync now"}},
		"bound": {boardsync.Status{Known: true, Bound: true, URL: "https://hub.example.com/b/1", Synced: at},
			[]string{`href="https://hub.example.com/b/1"`, "Sync now", "Unbind", "2027-01-04T09:05:00Z"}, []string{"Export to", "Problem"}},
		"failing": {boardsync.Status{Known: true, Bound: true, Problem: "hub answered 500: <b>x</b>", Retry: at},
			[]string{"hub answered 500: &lt;b&gt;x&lt;/b&gt;", "tries again at"}, nil},
		"unknown": {boardsync.Status{Problem: "Overwatch can't reach hub"}, []string{"still asking", "Try again"}, []string{"Export to", "Unbind"}},
		"busy":    {boardsync.Status{Known: true, Doing: boardsync.Export}, []string{"Exporting to"}, []string{"<button class=\"btn"}},
	} {
		tc.st.Target = "hub"
		b := page200(t, syncServer(t, &fakeSync{status: tc.st}), "/p/example/ledger")
		for _, x := range tc.has {
			if !strings.Contains(b, x) {
				t.Errorf("%s: no %q", name, x)
			}
		}
		for _, x := range tc.not {
			if strings.Contains(b, x) {
				t.Errorf("%s: has %q", name, x)
			}
		}
	}
}

// UAT X.10: Unbind asks in overwatch's own dialog, where Cancel comes first and has the focus.
func TestUnbindAsks(t *testing.T) {
	b := page200(t, syncServer(t, &fakeSync{status: boardsync.Status{Target: "hub", Known: true, Bound: true}}), "/p/example/ledger")
	d := regexp.MustCompile(`(?s)<dialog id="unbind-hub".*?</dialog>`).FindString(b)
	cancel, unbind := strings.Index(d, "data-close autofocus>Cancel"), strings.Index(d, `/unbind"`)
	if cancel < 0 || unbind < cancel {
		t.Error(d)
	}
	if strings.Count(b, `/unbind"`) != 1 {
		t.Error("a way to unbind outside the dialog")
	}
}

// UAT X.10: no page asks through the browser's own boxes.
func TestNoBrowserDialogs(t *testing.T) {
	native := regexp.MustCompile(`\b(confirm|alert|prompt)\(`)
	for _, dir := range []string{"../../web/ts", "../../web/templates"} {
		files, err := os.ReadDir(dir)
		if err != nil || len(files) == 0 {
			t.Fatal(dir, err)
		}
		for _, f := range files {
			if f.IsDir() {
				continue // vendored
			}
			b, err := os.ReadFile(filepath.Join(dir, f.Name())) //nolint:gosec // this repo's own files
			if err != nil {
				t.Fatal(err)
			}
			if m := native.Find(b); m != nil {
				t.Errorf("%s uses %s", f.Name(), m)
			}
		}
	}
}
