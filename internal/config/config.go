// Package config reads overwatch's settings from the environment and refuses to start on a bad one. The YAML file
// naming the repos to read (OVERWATCH_CONFIG) arrives in v0.1.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/hosts"
)

// Config is the server's settings.
type Config struct {
	// Listen is the address to serve on, OVERWATCH_LISTEN - default ":8080", the container's port.
	Listen string
	// AllowedHosts is the Host allow-list, OVERWATCH_ALLOWED_HOSTS - default hosts.DefaultAllowed.
	AllowedHosts hosts.List
	// ConfigFile is overwatch.yaml, OVERWATCH_CONFIG - required by serve, not by healthcheck.
	ConfigFile string
	// Poll is how often to look for changes instead of waiting for file events, OVERWATCH_POLL_INTERVAL - 0, the
	// default, uses events.
	Poll time.Duration
	// TokenFile holds the access token, OVERWATCH_TOKEN_FILE - required once a host beyond this machine is allowed.
	TokenFile string
	// Token is the file's contents, trimmed; when set, every request needs it.
	Token string
	// URL is the address you open overwatch at, OVERWATCH_URL - for the links on synced cards. A container can't know it.
	URL string
	// SessionsDir is where the Claude Code hook writes, OVERWATCH_SESSIONS_DIR - empty leaves the sessions out.
	SessionsDir string
	// PromptsDir is where the hook asks for permissions and reads the answers, OVERWATCH_PROMPTS_DIR - empty leaves
	// them to Claude Code. It needs a token: whoever opens the page can let a command run.
	PromptsDir string
	// StateDir is where the activity and its settings are saved, OVERWATCH_STATE_DIR - empty keeps them in memory.
	StateDir string
}

// minToken is the shortest token overwatch accepts: long enough that guessing it over the network isn't a plan.
const minToken = 32

// The shortest and longest poll: every look reads each doc's size and time, and a board minutes old isn't live.
const (
	minPoll = 500 * time.Millisecond
	maxPoll = 5 * time.Minute
)

// Load reads the settings through getenv (os.Getenv in the binary, a map in tests).
func Load(getenv func(string) string) (Config, error) {
	c := Config{Listen: ":8080"}
	if v := getenv("OVERWATCH_LISTEN"); v != "" {
		if err := validListen(v); err != nil {
			return Config{}, fmt.Errorf("OVERWATCH_LISTEN=%q: %w", v, err)
		}
		c.Listen = v
	}
	allowed := getenv("OVERWATCH_ALLOWED_HOSTS")
	if allowed == "" {
		allowed = hosts.DefaultAllowed
	}
	l, err := hosts.Parse(allowed)
	if err != nil {
		return Config{}, fmt.Errorf("OVERWATCH_ALLOWED_HOSTS: %w", err)
	}
	c.ConfigFile = getenv("OVERWATCH_CONFIG")
	c.SessionsDir = getenv("OVERWATCH_SESSIONS_DIR")
	c.StateDir = getenv("OVERWATCH_STATE_DIR")
	if v := getenv("OVERWATCH_POLL_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || (d != 0 && (d < minPoll || d > maxPoll)) {
			return Config{}, fmt.Errorf("OVERWATCH_POLL_INTERVAL=%q: want a time from %s to %s, such as 2s, or 0 to use file events", v, minPoll, maxPoll)
		}
		c.Poll = d
	}
	c.TokenFile = getenv("OVERWATCH_TOKEN_FILE")
	if c.TokenFile != "" {
		b, err := os.ReadFile(c.TokenFile)
		if err != nil {
			return Config{}, fmt.Errorf("OVERWATCH_TOKEN_FILE: can't read it - is it mounted? (%w)", err)
		}
		c.Token = strings.TrimSpace(string(b))
		if len(c.Token) < minToken {
			return Config{}, fmt.Errorf("OVERWATCH_TOKEN_FILE: the token is %d characters; it needs at least %d (openssl rand -hex 32 makes one)", len(c.Token), minToken)
		}
	}
	// another machine reaching overwatch must give a token (UAT 1.12)
	if wide := l.NonLoopback(); len(wide) > 0 && c.Token == "" {
		return Config{}, fmt.Errorf("OVERWATCH_ALLOWED_HOSTS: %s would let other machines reach overwatch, which needs an access token - set OVERWATCH_TOKEN_FILE to a file holding one", strings.Join(wide, ", "))
	}
	if c.PromptsDir = getenv("OVERWATCH_PROMPTS_DIR"); c.PromptsDir != "" {
		if c.Token == "" {
			return Config{}, fmt.Errorf("OVERWATCH_PROMPTS_DIR lets whoever opens Overwatch approve commands, which needs an access token - set OVERWATCH_TOKEN_FILE to a file holding one")
		}
		if c.SessionsDir == "" {
			return Config{}, fmt.Errorf("OVERWATCH_PROMPTS_DIR needs OVERWATCH_SESSIONS_DIR: the prompts show with their sessions")
		}
	}
	c.AllowedHosts = l
	if v := getenv("OVERWATCH_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return Config{}, fmt.Errorf("OVERWATCH_URL=%q: want the address you open Overwatch at, such as http://127.0.0.1:8686", v)
		}
		if !l.Allows(u.Host) {
			return Config{}, fmt.Errorf("OVERWATCH_URL=%q: OVERWATCH_ALLOWED_HOSTS doesn't allow that host, so the links would be refused", v)
		}
		c.URL = u.Scheme + "://" + u.Host
	}
	return c, nil
}

// Port is the port overwatch listens on, for `overwatch healthcheck`.
func (c Config) Port() string {
	_, port, _ := net.SplitHostPort(c.Listen)
	return port
}

func validListen(v string) error {
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		return fmt.Errorf("want host:port or :port")
	}
	if host != "" && net.ParseIP(host) == nil && host != "localhost" {
		return fmt.Errorf("host must be an IP address or localhost")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be 1-65535")
	}
	return nil
}
