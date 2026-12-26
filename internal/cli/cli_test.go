package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/overwatch/internal/config"
	"github.com/adegoodyer/overwatch/internal/version"
)

// UAT X.9 (so far): the server is never the zero value - every timeout is set.
func TestServerTimeouts(t *testing.T) {
	s := newHTTPServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.WriteTimeout == 0 || s.IdleTimeout == 0 || s.MaxHeaderBytes == 0 {
		t.Errorf("a timeout is unset: %+v", s)
	}
}

// UAT 0.10: healthcheck passes against a healthy server, sending a Host the server answers, and fails otherwise.
func TestHealthcheck(t *testing.T) {
	var gotHost string
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
		}
	}))
	defer ok.Close()
	addr := strings.TrimPrefix(ok.URL, "http://")
	if err := healthcheck(context.Background(), addr, "127.0.0.1:8080"); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	if gotHost != "127.0.0.1:8080" {
		t.Errorf("Host sent: %q", gotHost)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	if err := healthcheck(context.Background(), strings.TrimPrefix(bad.URL, "http://"), "127.0.0.1:8080"); err == nil {
		t.Error("a 503 must fail the check")
	}
	if err := healthcheck(context.Background(), "127.0.0.1:1", "127.0.0.1:1"); err == nil {
		t.Error("nothing listening must fail the check")
	}
}

func TestHostHeader(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"OVERWATCH_LISTEN": ":9090", "OVERWATCH_ALLOWED_HOSTS": "localhost:*"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := hostHeader(cfg); got != "localhost:9090" {
		t.Errorf("hostHeader = %q", got)
	}
}

func TestCheckAndVersion(t *testing.T) {
	var out bytes.Buffer
	c := checkCmd(func(string) string { return "" })
	c.SetArgs(nil)
	c.SetOut(&out)
	if err := c.Execute(); err != nil || !strings.Contains(out.String(), "ok: listening on :8080") || !strings.Contains(out.String(), "no config checked") {
		t.Errorf("check: %v %q", err, out.String())
	}
	out.Reset()
	c = checkCmd(func(k string) string {
		if k == "OVERWATCH_ALLOWED_HOSTS" {
			return "overwatch.lan:*"
		}
		return ""
	})
	c.SetArgs(nil)
	c.SetOut(&out)
	c.SetErr(&out)
	if err := c.Execute(); err == nil || !strings.Contains(out.String(), "OVERWATCH_ALLOWED_HOSTS") {
		t.Errorf("check should refuse a wide host: %v %q", err, out.String())
	}
	out.Reset()
	v := versionCmd(version.Info{Release: "v0.0.1", Commit: "abcd1234"})
	v.SetArgs(nil)
	v.SetOut(&out)
	if err := v.Execute(); err != nil || out.String() != "v0.0.1 (abcd1234)\n" {
		t.Errorf("version: %v %q", err, out.String())
	}
}

// UAT 1.1: check names the file, line and field of every problem, and exits non-zero.
func TestCheckConfig(t *testing.T) {
	// a real, empty repo made by go-git, and no sync targets - the check reaches nothing outside the test
	repoDir := t.TempDir()
	if _, err := git.PlainInit(repoDir, false); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "overwatch.yaml")
	if err := os.WriteFile(good, []byte("repos:\n  - name: example\n    path: "+repoDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := checkCmd(func(string) string { return "" })
	c.SetArgs([]string{good})
	c.SetOut(&out)
	if err := c.Execute(); err != nil || !strings.Contains(out.String(), "1 repo(s): example; 0 sync target(s)") || !strings.Contains(out.String(), "ok: example: 1 checkout(s)") {
		t.Errorf("good: %v %q", err, out.String())
	}

	bad := filepath.Join(t.TempDir(), "overwatch.yaml")
	if err := os.WriteFile(bad, []byte("repos:\n  - name: x\n    path: here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	c = checkCmd(func(k string) string {
		if k == "OVERWATCH_CONFIG" {
			return bad
		}
		return ""
	})
	c.SetArgs(nil)
	c.SetOut(&out)
	c.SetErr(&out)
	if err := c.Execute(); err == nil || !strings.Contains(out.String(), bad+":3: repos.0.path") {
		t.Errorf("bad: %v %q", err, out.String())
	}
}

// init's file loads, and a second run doesn't write over it.
func TestInit(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "shop")
	if _, err := git.PlainInit(repoDir, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "ROADMAP.md"), []byte("- [ ] a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "overwatch.yaml")
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		c := initCmd()
		c.SilenceErrors, c.SilenceUsage = true, true
		c.SetArgs(args)
		c.SetOut(&out)
		c.SetErr(&out)
		err := c.Execute()
		return out.String(), err
	}
	if out, err := run(repoDir); err != nil || !strings.Contains(out, "roadmap: ROADMAP.md") {
		t.Errorf("printed: %v %s", err, out)
	}
	if out, err := run(repoDir, "--out", file); err != nil {
		t.Errorf("written: %v %s", err, out)
	}
	if _, err := loadRepos(file); err != nil {
		t.Error(err)
	}
	if out, err := run(repoDir, "-o", file); err == nil || !strings.Contains(out, "is there already") {
		t.Errorf("again: %v %s", err, out)
	}
}
