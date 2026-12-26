package board

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
)

const (
	settle  = 200 * time.Millisecond // how long files must be quiet before a build
	atMost  = time.Second            // but a page still moves while an agent keeps saving
	sweep   = 5 * time.Minute        // a build in case an event was missed
	pollGap = 2 * time.Second        // how often to look when file events can't be had
)

// Live holds the current board and the feed of what changed, rebuilding when the files do.
type Live struct {
	bl   *Builder
	log  *slog.Logger
	poll time.Duration // 0: file events
	add  func(w *fsnotify.Watcher, dir string) error

	saving sync.Mutex // one save at a time

	mu      sync.Mutex
	cur     *Board
	seq     uint64 // goes up with each board that differs from the last
	feed    []Event
	lastID  uint64
	path    string // where the feed is saved; empty keeps it in memory only
	days    int    // how long events are kept, 0 for no limit
	notice  string // why it polls, for the pages
	waiting map[chan struct{}]bool
	watched uint64 // file events received
	polled  uint64 // builds made by looking
}

// NewLive builds the first board now, so the server starts with one. poll looks at the files that often instead of
// waiting for events; 0 uses events.
func NewLive(cfg *repoconfig.Config, poll time.Duration, log *slog.Logger) *Live {
	bl := NewBuilder(cfg)
	return &Live{bl: bl, log: log, poll: poll, add: (*fsnotify.Watcher).Add, cur: bl.Build(), waiting: map[chan struct{}]bool{}}
}

// Current is the board to show.
func (l *Live) Current() *Board {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cur
}

// Seq is the board's number: it goes up whenever a page could look different.
func (l *Live) Seq() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seq
}

// Events is the feed, newest first.
func (l *Live) Events() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.feed
}

// Notice says why changes may take longer to show; empty when file events work.
func (l *Live) Notice() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.notice
}

// Counts is how many file events came and how many times it looked instead, for the metrics.
func (l *Live) Counts() (watched, polled uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.watched, l.polled
}

func (l *Live) count(n *uint64) {
	l.mu.Lock()
	*n++
	l.mu.Unlock()
}

// Subscribe returns a channel that gets a value after each change; done ends it.
func (l *Live) Subscribe() (changed <-chan struct{}, done func()) {
	ch := make(chan struct{}, 1)
	l.mu.Lock()
	l.waiting[ch] = true
	l.mu.Unlock()
	return ch, func() {
		l.mu.Lock()
		delete(l.waiting, ch)
		l.mu.Unlock()
	}
}

// Touch tells open pages to fetch themselves again though no file changed: a sync's status did.
func (l *Live) Touch() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	l.tell()
}

// tell wakes everyone waiting for a change; the caller holds the lock.
func (l *Live) tell() {
	for ch := range l.waiting {
		select {
		case ch <- struct{}{}:
		default: // it hasn't looked since the last one, and will see this too
		}
	}
}

// Image serves the image lookups of the current board.
func (l *Live) Image(repo, checkout, rel string) (string, []string, bool) {
	return l.Current().Image(repo, checkout, rel)
}

// rebuild builds a board and tells the pages when it differs from the last.
func (l *Live) rebuild() {
	old := l.Current()
	b := l.bl.Build()
	fresh := l.bl.changes(old, b)
	differs := len(fresh) > 0 || !same(old, b)
	l.mu.Lock()
	l.cur = b
	most := MaxEvents
	if l.path != "" {
		most = MaxKept
	}
	l.feed = addEvents(l.feed, fresh, &l.lastID, most)
	expired := l.expire(b.Built)
	if differs || expired {
		l.seq++
		l.tell()
	}
	l.mu.Unlock()
	if len(fresh) > 0 || expired {
		if err := l.save(); err != nil {
			l.log.Error("the activity couldn't be saved", "error", err.Error())
		}
	}
	if differs {
		l.log.Info("board changed", "events", len(fresh), "ms", b.Took.Milliseconds())
	}
}

// same is whether two boards would show the same pages.
func same(a, b *Board) bool {
	if len(a.Projects) != len(b.Projects) || len(a.Checkouts) != len(b.Checkouts) || len(a.Warnings) != len(b.Warnings) {
		return false
	}
	for i, c := range a.Checkouts {
		if d := b.Checkouts[i]; c.Name != d.Name || c.Branch != d.Branch || c.Head != d.Head || a.active(c) != b.active(d) {
			return false
		}
	}
	for i, p := range a.Projects {
		q := b.Projects[i]
		if p.ID != q.ID || len(p.Worktrees) != len(q.Worktrees) || (p.Main == nil) != (q.Main == nil) {
			return false
		}
		if p.Main != nil && !sameView(p.Main, q.Main) {
			return false
		}
		for j := range p.Worktrees {
			if !sameView(p.Worktrees[j], q.Worktrees[j]) {
				return false
			}
		}
	}
	return true
}

// ActiveFor is how long after its last sign of work a worktree counts as active.
const ActiveFor = 5 * time.Minute

// active is whether a checkout was active when the board was built.
func (b *Board) active(c *repos.Checkout) bool { return b.Built.Sub(c.Active) < ActiveFor }

// calm is how long until the next worktree stops being active, which pages must show though no file changes.
func (l *Live) calm() time.Duration {
	b, next := l.Current(), sweep
	for _, c := range b.Checkouts {
		if left := time.Until(c.Active.Add(ActiveFor)); b.active(c) && left < next {
			next = left
		}
	}
	return max(next, 0) + time.Second
}

func sameView(a, b *View) bool {
	if a.Checkout != b.Checkout || len(a.Docs) != len(b.Docs) {
		return false
	}
	for i, d := range a.Docs {
		if e := b.Docs[i]; d.Rel != e.Rel || d.sum != e.sum || d.Changed != e.Changed || d.Problem != e.Problem {
			return false
		}
	}
	return slices.Equal(a.Findings, b.Findings) // a link can break without its doc changing
}

// Run keeps the board up to date until ctx ends: by file events, or by looking every so often when polling was asked
// for or events can't be had (UAT N.12).
func (l *Live) Run(ctx context.Context) {
	if l.poll == 0 {
		err := l.watch(ctx)
		if ctx.Err() != nil {
			return
		}
		why := "file events aren't available here"
		if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EMFILE) {
			why = "other programs have used up this machine's file watches (fs.inotify.max_user_watches)"
		}
		l.mu.Lock()
		l.poll, l.notice = pollGap, why+", so Overwatch looks for changes every "+pollGap.String()
		l.seq++
		l.mu.Unlock()
		l.log.Warn("polling instead of file events", "error", err.Error())
	}
	t := time.NewTicker(l.poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.count(&l.polled)
			l.rebuild()
		}
	}
}

// watch rebuilds on file events, returning when they fail.
func (l *Live) watch(ctx context.Context) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }()
	watched := map[string]bool{}
	follow := func() (added bool, err error) {
		want := map[string]bool{}
		for _, d := range l.Current().Watch {
			want[d] = true
			if watched[d] {
				continue
			}
			if err := l.add(w, d); err != nil {
				if errors.Is(err, syscall.ENOENT) {
					continue // gone since the build; its parent's event is on its way
				}
				return added, err
			}
			watched[d], added = true, true
		}
		for d := range watched {
			if !want[d] {
				_ = w.Remove(d) // already gone when the directory was removed
				delete(watched, d)
			}
		}
		return added, nil
	}
	if _, err := follow(); err != nil {
		return err
	}
	l.rebuild() // what changed between the first build and the watches
	quiet, sweeps := time.NewTimer(sweep), time.NewTicker(sweep)
	quiet.Stop()
	defer quiet.Stop()
	defer sweeps.Stop()
	calm := time.NewTimer(l.calm()) // when a worktree's "active" mark runs out
	defer calm.Stop()
	var since time.Time // the first event of a burst
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e, ok := <-w.Events:
			if !ok {
				return errors.New("the watch closed")
			}
			l.count(&l.watched)
			if e.Op == fsnotify.Chmod {
				continue
			}
			if e.Has(fsnotify.Remove) || e.Has(fsnotify.Rename) {
				delete(watched, e.Name) // a directory that comes back needs a new watch
			}
			if since.IsZero() {
				since = time.Now()
			}
			quiet.Reset(min(settle, max(0, atMost-time.Since(since))))
			continue
		case err := <-w.Errors:
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				return err
			}
			// events were lost: build anyway
		case <-quiet.C:
		case <-sweeps.C:
		case <-calm.C:
		}
		since = time.Time{}
		l.rebuild()
		calm.Reset(l.calm())
		added, err := follow()
		if err != nil {
			return err
		}
		if added { // something may have been written in a new directory before its watch was on
			quiet.Reset(settle)
			since = time.Now()
		}
	}
}
