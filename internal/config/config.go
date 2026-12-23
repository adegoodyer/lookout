// Package config reads lookout's settings from the environment and refuses to start on a bad one. The YAML file
// naming the repos to read (LOOKOUT_CONFIG) arrives in v0.1.
package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/adegoodyer/lookout/internal/hosts"
)

// Config is the server's settings.
type Config struct {
	// Listen is the address to serve on, LOOKOUT_LISTEN - default ":8080", the container's port.
	Listen string
	// AllowedHosts is the Host allow-list, LOOKOUT_ALLOWED_HOSTS - default hosts.DefaultAllowed.
	AllowedHosts hosts.List
	// ConfigFile is lookout.yaml, LOOKOUT_CONFIG - required by serve, not by healthcheck.
	ConfigFile string
	// TokenFile holds the access token, LOOKOUT_TOKEN_FILE - required once a host beyond this machine is allowed.
	TokenFile string
}

// Load reads the settings through getenv (os.Getenv in the binary, a map in tests).
func Load(getenv func(string) string) (Config, error) {
	c := Config{Listen: ":8080"}
	if v := getenv("LOOKOUT_LISTEN"); v != "" {
		if err := validListen(v); err != nil {
			return Config{}, fmt.Errorf("LOOKOUT_LISTEN=%q: %w", v, err)
		}
		c.Listen = v
	}
	allowed := getenv("LOOKOUT_ALLOWED_HOSTS")
	if allowed == "" {
		allowed = hosts.DefaultAllowed
	}
	l, err := hosts.Parse(allowed)
	if err != nil {
		return Config{}, fmt.Errorf("LOOKOUT_ALLOWED_HOSTS: %w", err)
	}
	c.ConfigFile = getenv("LOOKOUT_CONFIG")
	c.TokenFile = getenv("LOOKOUT_TOKEN_FILE")
	if wide := l.NonLoopback(); len(wide) > 0 {
		// another machine reaching lookout must give a token (UAT 1.12)
		if c.TokenFile == "" {
			return Config{}, fmt.Errorf("LOOKOUT_ALLOWED_HOSTS: %s would let other machines reach lookout, which needs an access token - set LOOKOUT_TOKEN_FILE to a file holding one", strings.Join(wide, ", "))
		}
		// refused until the token is checked on every request, so no build lets other machines in without it
		if !tokenChecked {
			return Config{}, fmt.Errorf("LOOKOUT_ALLOWED_HOSTS: %s would let other machines reach lookout, and this build doesn't check the access token yet", strings.Join(wide, ", "))
		}
	}
	c.AllowedHosts = l
	return c, nil
}

// tokenChecked turns on with the sign-in that checks LOOKOUT_TOKEN_FILE's token on every request.
var tokenChecked = false

// Port is the port lookout listens on, for `lookout healthcheck`.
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
