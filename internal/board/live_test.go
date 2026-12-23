package board

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/adegoodyer/lookout/internal/repoconfig"
)

// A stale board starts one rebuild, the old board answers until the new one is swapped in, and a fresh board starts
// none - so a page reload shows a change without lookout reading the repos while nobody is looking.
func TestLiveRebuild(t *testing.T) {
	var builds atomic.Int32
	release := make(chan struct{})
	build := func(*repoconfig.Config) *Board {
		n := builds.Add(1)
		if n > 1 {
			<-release // hold the rebuild until the test lets it finish
		}
		return &Board{Built: time.Now(), Repos: []string{string(rune('a' + n - 1))}}
	}
	l := newLive(&repoconfig.Config{}, build, 50*time.Millisecond)
	first := l.Current()
	if first.Repos[0] != "a" || builds.Load() != 1 {
		t.Fatalf("first build: %v %d", first.Repos, builds.Load())
	}
	time.Sleep(60 * time.Millisecond)
	for i := 0; i < 5; i++ { // many requests while stale: one rebuild, the old board meanwhile
		if b := l.Current(); b != first {
			t.Fatal("a stale board should still answer while the rebuild runs")
		}
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for l.Current().Repos[0] != "b" {
		if time.Now().After(deadline) {
			t.Fatal("the rebuilt board never arrived")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := builds.Load(); n != 2 {
		t.Errorf("builds: %d, want 2 - one first, one rebuild", n)
	}
	l.Current() // fresh: no new build
	time.Sleep(10 * time.Millisecond)
	if n := builds.Load(); n != 2 {
		t.Errorf("a fresh board started a build: %d", n)
	}
}
