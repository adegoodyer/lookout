package board

import (
	"sync"
	"time"

	"github.com/adegoodyer/lookout/internal/repoconfig"
)

// MaxAge is how old a board may be before a request starts a new build. Until the file watcher, this is how a page
// reload shows a change; nothing is rebuilt while nobody is looking.
const MaxAge = 5 * time.Second

// Live holds the current board and rebuilds it in the background when a request finds it stale - one build at a
// time, the current board answering meanwhile.
type Live struct {
	cfg      *repoconfig.Config
	mu       sync.Mutex
	cur      *Board
	building bool
	build    func(*repoconfig.Config) *Board
	maxAge   time.Duration
}

// NewLive builds the first board now, so the server starts with one.
func NewLive(cfg *repoconfig.Config) *Live {
	return newLive(cfg, Build, MaxAge)
}

func newLive(cfg *repoconfig.Config, build func(*repoconfig.Config) *Board, maxAge time.Duration) *Live {
	return &Live{cfg: cfg, cur: build(cfg), build: build, maxAge: maxAge}
}

// Current is the board to show, starting a rebuild when it is older than MaxAge.
func (l *Live) Current() *Board {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.building && time.Since(l.cur.Built) > l.maxAge {
		l.building = true
		go func() {
			b := l.build(l.cfg)
			l.mu.Lock()
			l.cur, l.building = b, false
			l.mu.Unlock()
		}()
	}
	return l.cur
}

// Image serves the image lookups of the current board.
func (l *Live) Image(repo, checkout, rel string) (string, []string, bool) {
	l.mu.Lock()
	b := l.cur
	l.mu.Unlock()
	return b.Image(repo, checkout, rel)
}
