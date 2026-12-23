package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.Port() != "8080" || !c.AllowedHosts.Allows("127.0.0.1:8686") {
		t.Errorf("defaults: %+v", c)
	}
}

func TestBadListen(t *testing.T) {
	for _, v := range []string{"8080", "example.com:8080", ":0", ":70000", ":http"} {
		_, err := Load(env(map[string]string{"LOOKOUT_LISTEN": v}))
		if err == nil || !strings.Contains(err.Error(), "LOOKOUT_LISTEN") {
			t.Errorf("LOOKOUT_LISTEN=%q: %v", v, err)
		}
	}
}

// Until the token arrives (UAT 1.12), a host beyond this machine stops the start, naming the setting and the host.
func TestNonLoopbackRefused(t *testing.T) {
	_, err := Load(env(map[string]string{"LOOKOUT_ALLOWED_HOSTS": "localhost:*,lookout.lan:8686"}))
	if err == nil || !strings.Contains(err.Error(), "LOOKOUT_ALLOWED_HOSTS") || !strings.Contains(err.Error(), "lookout.lan:8686") {
		t.Errorf("want a refusal naming the host: %v", err)
	}
}

func TestBadAllowedHosts(t *testing.T) {
	_, err := Load(env(map[string]string{"LOOKOUT_ALLOWED_HOSTS": "localhost"}))
	if err == nil || !strings.Contains(err.Error(), "host:port") {
		t.Errorf("want host:port: %v", err)
	}
}
