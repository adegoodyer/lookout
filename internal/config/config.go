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
	if wide := l.NonLoopback(); len(wide) > 0 {
		// reaching lookout from another machine needs a token, which comes in v0.1 - until then it isn't allowed at all
		return Config{}, fmt.Errorf("LOOKOUT_ALLOWED_HOSTS: %s would let other machines reach lookout, which needs an access token - not supported in this release", strings.Join(wide, ", "))
	}
	c.AllowedHosts = l
	return c, nil
}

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
