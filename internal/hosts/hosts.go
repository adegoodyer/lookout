// Package hosts decides which Host headers overwatch answers. A local web app is open to DNS rebinding: a page on
// another site points a name it controls at 127.0.0.1 and reads the app through it. Answering only the names it was
// meant to be reached by stops that, because the browser still sends the attacker's name in the Host header.
package hosts

import (
	"fmt"
	"net"
	"strings"
)

// DefaultAllowed is the allow-list when OVERWATCH_ALLOWED_HOSTS isn't set: this machine only, on any port, because
// the port published on the host differs from the one overwatch listens on inside a container.
const DefaultAllowed = "127.0.0.1:*,localhost:*,[::1]:*"

// Pattern is one allowed host: a name or address and a port, where the port may be "*".
type Pattern struct {
	Host string
	Port string
}

// List is the parsed allow-list.
type List []Pattern

// Parse reads a comma-separated list of host:port patterns. Each needs a port (or "*"), so "localhost" alone is
// refused rather than guessed at.
func Parse(s string) (List, error) {
	var l List
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		host, port, err := net.SplitHostPort(item)
		if err != nil || host == "" || port == "" {
			return nil, fmt.Errorf("%q: want host:port, with * for any port", item)
		}
		l = append(l, Pattern{Host: strings.ToLower(host), Port: port})
	}
	if len(l) == 0 {
		return nil, fmt.Errorf("no hosts given")
	}
	return l, nil
}

// Allows reports whether a request's Host header matches the list. A Host without a port gets the scheme's
// default, which an allowed "*" port matches but a specific port does not.
func (l List) Allows(hostHeader string) bool {
	host, port, err := net.SplitHostPort(hostHeader)
	if err != nil {
		host, port = hostHeader, "80"
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, p := range l {
		if p.Host == host && (p.Port == "*" || p.Port == port) {
			return true
		}
	}
	return false
}

// NonLoopback returns the patterns that reach beyond this machine. overwatch refuses to start with any until it can
// require a token for them (UAT 1.12).
func (l List) NonLoopback() []string {
	var out []string
	for _, p := range l {
		if !IsLoopback(p.Host) {
			out = append(out, net.JoinHostPort(p.Host, p.Port))
		}
	}
	return out
}

// IsLoopback reports whether a name or address means this machine: localhost or a loopback address.
func IsLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
