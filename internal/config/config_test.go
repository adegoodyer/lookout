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
	if c.Listen != ":8080" || c.Port() != "8080" || !c.AllowedHosts.Allows("127.0.0.1:8686") || c.ConfigFile != "" {
		t.Errorf("defaults: %+v", c)
	}
}

func TestConfigFile(t *testing.T) {
	c, err := Load(env(map[string]string{"LOOKOUT_CONFIG": "/etc/lookout/lookout.yaml"}))
	if err != nil || c.ConfigFile != "/etc/lookout/lookout.yaml" {
		t.Errorf("%+v %v", c, err)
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

// UAT 1.12: a host beyond this machine with no LOOKOUT_TOKEN_FILE stops the start, naming the host and the setting.
func TestNonLoopbackNeedsToken(t *testing.T) {
	_, err := Load(env(map[string]string{"LOOKOUT_ALLOWED_HOSTS": "localhost:*,lookout.lan:8686"}))
	if err == nil || !strings.Contains(err.Error(), "lookout.lan:8686") || !strings.Contains(err.Error(), "LOOKOUT_TOKEN_FILE") {
		t.Errorf("want a refusal naming the host and LOOKOUT_TOKEN_FILE: %v", err)
	}
}

// Until the token is checked on every request, a token file doesn't let other machines in either.
func TestNonLoopbackRefusedUntilTokenChecked(t *testing.T) {
	_, err := Load(env(map[string]string{"LOOKOUT_ALLOWED_HOSTS": "lookout.lan:*", "LOOKOUT_TOKEN_FILE": "/run/secrets/token"}))
	if err == nil || !strings.Contains(err.Error(), "doesn't check the access token yet") {
		t.Errorf("want a refusal: %v", err)
	}
}

func TestBadAllowedHosts(t *testing.T) {
	_, err := Load(env(map[string]string{"LOOKOUT_ALLOWED_HOSTS": "localhost"}))
	if err == nil || !strings.Contains(err.Error(), "host:port") {
		t.Errorf("want host:port: %v", err)
	}
}
