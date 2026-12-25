package hosts

import "testing"

// UAT N.1: a request with someone else's host name is refused; this machine's names are answered on any port.
func TestAllows(t *testing.T) {
	l, err := Parse(DefaultAllowed)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]bool{
		"127.0.0.1:8686":      true,
		"localhost:8080":      true,
		"LOCALHOST:8686":      true,
		"localhost.:8686":     true,
		"[::1]:8686":          true,
		"localhost":           true, // no port: the scheme's default, which "*" matches
		"evil.example:8686":   false,
		"127.0.0.1.nip.io:80": false,
		"192.168.1.10:8686":   false,
		"":                    false,
	} {
		if got := l.Allows(host); got != want {
			t.Errorf("Allows(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestSpecificPort(t *testing.T) {
	l, err := Parse("localhost:8686")
	if err != nil {
		t.Fatal(err)
	}
	if !l.Allows("localhost:8686") || l.Allows("localhost:9000") || l.Allows("localhost") {
		t.Error("a specific port must match exactly")
	}
}

func TestParseRefuses(t *testing.T) {
	for _, s := range []string{"", " , ", "localhost", "localhost:", ":8686"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) should fail", s)
		}
	}
}

func TestNonLoopback(t *testing.T) {
	l, err := Parse("127.0.0.1:*,localhost:*,[::1]:*,127.0.0.2:80,overwatch.lan:*,10.0.0.5:8686")
	if err != nil {
		t.Fatal(err)
	}
	got := l.NonLoopback()
	if len(got) != 2 || got[0] != "overwatch.lan:*" || got[1] != "10.0.0.5:8686" {
		t.Errorf("NonLoopback = %v", got)
	}
}
