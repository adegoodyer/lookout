package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.Port() != "8080" || !c.AllowedHosts.Allows("127.0.0.1:8686") || c.ConfigFile != "" {
		t.Errorf("defaults: %+v", c)
	}
}

func TestConfigFile(t *testing.T) {
	c, err := Load(env(map[string]string{"OVERWATCH_CONFIG": "/etc/overwatch/overwatch.yaml"}))
	if err != nil || c.ConfigFile != "/etc/overwatch/overwatch.yaml" {
		t.Errorf("%+v %v", c, err)
	}
}

func TestBadListen(t *testing.T) {
	for _, v := range []string{"8080", "example.com:8080", ":0", ":70000", ":http"} {
		_, err := Load(env(map[string]string{"OVERWATCH_LISTEN": v}))
		if err == nil || !strings.Contains(err.Error(), "OVERWATCH_LISTEN") {
			t.Errorf("OVERWATCH_LISTEN=%q: %v", v, err)
		}
	}
}

// UAT 1.12: a host beyond this machine with no OVERWATCH_TOKEN_FILE stops the start, naming the host and the setting.
func TestNonLoopbackNeedsToken(t *testing.T) {
	_, err := Load(env(map[string]string{"OVERWATCH_ALLOWED_HOSTS": "localhost:*,overwatch.lan:8686"}))
	if err == nil || !strings.Contains(err.Error(), "overwatch.lan:8686") || !strings.Contains(err.Error(), "OVERWATCH_TOKEN_FILE") {
		t.Errorf("want a refusal naming the host and OVERWATCH_TOKEN_FILE: %v", err)
	}
}

// With a token, a host beyond this machine is allowed; the token file must be there and long enough.
func TestToken(t *testing.T) {
	dir := t.TempDir()
	good, short := filepath.Join(dir, "good"), filepath.Join(dir, "short")
	if err := os.WriteFile(good, []byte(strings.Repeat("a1", 16)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(short, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{"OVERWATCH_ALLOWED_HOSTS": "overwatch.lan:*", "OVERWATCH_TOKEN_FILE": good}))
	if err != nil || c.Token != strings.Repeat("a1", 16) || !c.AllowedHosts.Allows("overwatch.lan:8686") {
		t.Errorf("good token: %+v %v", c, err)
	}
	for file, want := range map[string]string{short: "at least 32", filepath.Join(dir, "missing"): "can't read it"} {
		_, err := Load(env(map[string]string{"OVERWATCH_TOKEN_FILE": file}))
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestBadAllowedHosts(t *testing.T) {
	_, err := Load(env(map[string]string{"OVERWATCH_ALLOWED_HOSTS": "localhost"}))
	if err == nil || !strings.Contains(err.Error(), "host:port") {
		t.Errorf("want host:port: %v", err)
	}
}

func TestPollInterval(t *testing.T) {
	for v, want := range map[string]time.Duration{"": 0, "0": 0, "2s": 2 * time.Second, "500ms": 500 * time.Millisecond} {
		if c, err := Load(env(map[string]string{"OVERWATCH_POLL_INTERVAL": v})); err != nil || c.Poll != want {
			t.Errorf("%q: %s, %v", v, c.Poll, err)
		}
	}
	for _, v := range []string{"2", "1ms", "-2s", "1h", "often"} {
		if _, err := Load(env(map[string]string{"OVERWATCH_POLL_INTERVAL": v})); err == nil || !strings.Contains(err.Error(), "OVERWATCH_POLL_INTERVAL") {
			t.Errorf("%q: %v", v, err)
		}
	}
}

func TestURL(t *testing.T) {
	for v, want := range map[string]string{"": "", "http://127.0.0.1:8686": "http://127.0.0.1:8686", "http://localhost:8686/": "http://localhost:8686"} {
		c, err := Load(func(k string) string { return map[string]string{"OVERWATCH_URL": v}[k] })
		if err != nil || c.URL != want {
			t.Errorf("%q: %q, %v", v, c.URL, err)
		}
	}
	for _, v := range []string{"127.0.0.1:8686", "ftp://127.0.0.1", "http://127.0.0.1/x", "http://a:b@127.0.0.1", "http://overwatch.example.com"} {
		if _, err := Load(func(k string) string { return map[string]string{"OVERWATCH_URL": v}[k] }); err == nil {
			t.Errorf("%q is accepted", v)
		}
	}
}
