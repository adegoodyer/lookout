package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adegoodyer/lookout/internal/config"
	"github.com/adegoodyer/lookout/internal/version"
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
		return map[string]string{"LOOKOUT_LISTEN": ":9090", "LOOKOUT_ALLOWED_HOSTS": "localhost:*"}[k]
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
	c.SetOut(&out)
	if err := c.Execute(); err != nil || !strings.Contains(out.String(), "ok: listening on :8080") {
		t.Errorf("check: %v %q", err, out.String())
	}
	out.Reset()
	c = checkCmd(func(k string) string {
		if k == "LOOKOUT_ALLOWED_HOSTS" {
			return "lookout.lan:*"
		}
		return ""
	})
	c.SetOut(&out)
	c.SetErr(&out)
	if err := c.Execute(); err == nil || !strings.Contains(out.String(), "LOOKOUT_ALLOWED_HOSTS") {
		t.Errorf("check should refuse a wide host: %v %q", err, out.String())
	}
	out.Reset()
	v := versionCmd(version.Info{Release: "v0.0.1", Commit: "abcd1234"})
	v.SetOut(&out)
	if err := v.Execute(); err != nil || out.String() != "v0.0.1 (abcd1234)\n" {
		t.Errorf("version: %v %q", err, out.String())
	}
}
