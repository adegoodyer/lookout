package sessions

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLook(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("b.json", `{"id":"b","name":"two","state":"idle","since":"2027-01-10T09:00:00Z","last":"`+strings.Repeat("é", 400)+`"}`)
	write("a.json", `{"id":"a","name":"one","state":"waiting","for":"permission"}`)
	write("half.json", `{"id":"c","sta`)
	write("odd.json", `{"id":"d","state":"dancing"}`)
	write("old.json", `{"id":"e","state":"busy","boot":"another-boot"}`)
	write("a.key", "secret")
	write("big.json", `{"id":"f","state":"busy","name":"`+strings.Repeat("x", maxSize)+`"}`)
	r := New(dir, slog.New(slog.DiscardHandler), func() {})
	r.boot = "this-boot"
	r.look()
	got := r.Current()
	if len(got) != 2 || got[0].ID != "a" || got[0].For != "permission" || got[1].ID != "b" || len([]rune(got[1].Last)) != maxLast+1 {
		t.Fatalf("sessions: %+v", got)
	}
	if r.look() {
		t.Error("nothing changed, so there is nothing to tell")
	}
	write("a.json", `{"id":"a","name":"one","state":"busy"}`)
	if !r.look() || r.Current()[0].State != Busy {
		t.Error("a new state wasn't seen")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if !r.look() || r.look() || len(r.Current()) != 0 {
		t.Error("a missing directory is no sessions, told once")
	}
}

func TestDismissedUntilItDoesSomething(t *testing.T) {
	dir, saved := t.TempDir(), filepath.Join(t.TempDir(), "dismissed.json")
	put := func(state, since string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "a.json"), []byte(`{"id":"a","state":"`+state+`","since":"`+since+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open := func() *Reader {
		r := New(dir, slog.New(slog.DiscardHandler), func() {})
		if err := r.Remember(saved); err != nil {
			t.Fatal(err)
		}
		return r
	}
	put("idle", "2027-01-10T09:00:00Z")
	r := open()
	if ok, err := r.Dismiss("other"); ok || err != nil {
		t.Errorf("an unknown one: %v %v", ok, err)
	}
	if ok, err := r.Dismiss("a"); !ok || err != nil || len(r.Current()) != 0 {
		t.Errorf("dismissed: %v %v %v", ok, err, r.Current())
	}
	r = open()
	if len(r.Current()) != 0 {
		t.Error("it came back after a restart")
	}
	put("busy", "2027-01-10T09:05:00Z")
	r.look()
	if len(r.Current()) != 1 {
		t.Error("it did something and is still hidden")
	}
	if ok, _ := r.Dismiss("a"); ok {
		t.Error("a busy one was dismissed")
	}
}
