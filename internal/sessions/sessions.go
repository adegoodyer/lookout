// Package sessions reads what the Claude Code hook (hooks/claude-sessions.py) writes about each running session: one
// small JSON file per session in a directory of its own. Overwatch never reads Claude Code's files, which hold keys and
// whole conversations.
package sessions

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

// The states a session can be in.
const (
	Busy    = "busy"
	Idle    = "idle"    // it finished its turn: the next message is yours
	Waiting = "waiting" // it can't go on without you: a permission or a question
)

const (
	every    = time.Second // the files are few and tiny, and a bind mount doesn't always pass file events on
	maxFiles = 200
	maxSize  = 32 << 10
	maxLast  = 300
)

// Session is one running session.
type Session struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	State   string    `json:"state"`
	For     string    `json:"for"`     // what a waiting one waits for
	Since   time.Time `json:"since"`   // when it came to this state
	Path    string    `json:"path"`    // what it worked on last, or where it was started
	Last    string    `json:"last"`    // a line of its last message, while it isn't busy
	Asks    bool      `json:"asks"`    // Last is a question
	Window  string    `json:"window"`  // where to find it
	Link    string    `json:"link"`    // the vscode:// link that brings up its window
	Muted   bool      `json:"muted"`   // it touched a folder that is kept out of Overwatch, so what it says isn't here
	Running int       `json:"running"` // tasks still going in the background after its turn ended
	Seeded  bool      `json:"seeded"`  // no hook has run in it yet, so agents it left running wouldn't show
	Empty   bool      `json:"empty"`   // a new chat or a cleared one, with nothing in it to answer
	Trail   []Turn    `json:"trail"`   // when it worked, waited and finished, oldest first
	Boot    string    `json:"boot"`    // the boot it was started in, so none outlives a restart of the machine
}

// Turn is when a session began to work (Busy), to wait for the reader (Waiting) or to have nothing to do (Idle).
type Turn struct {
	State string
	At    time.Time
}

// UnmarshalJSON reads the hook's ["busy", "2026-01-02T15:04:05Z"].
func (t *Turn) UnmarshalJSON(b []byte) error {
	var pair [2]string
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339, pair[1])
	t.State, t.At = pair[0], at
	return err
}

// Reader keeps the sessions up to date.
type Reader struct {
	dir     string
	boot    string
	log     *slog.Logger
	changed func()

	mu        sync.Mutex
	cur       []Session
	dismissed map[string]time.Time // when the state they were dismissed in began
	path      string               // where those are saved
	bad       bool                 // the directory couldn't be read, and the log says so already
}

// New reads the sessions once. changed is called whenever a later look finds them different.
func New(dir string, log *slog.Logger, changed func()) *Reader {
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id") // not on macOS, where nothing is compared
	r := &Reader{dir: dir, boot: strings.TrimSpace(string(boot)), log: log, changed: changed}
	r.look()
	return r
}

// Current is the sessions that aren't dismissed, in the order of their ids.
func (r *Reader) Current() []Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Session, 0, len(r.cur))
	for _, s := range r.cur {
		if at, ok := r.dismissed[s.ID]; !ok || !at.Equal(s.Since) || s.State == Busy {
			out = append(out, s)
		}
	}
	return out
}

// Run looks again every second until ctx ends.
func (r *Reader) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if r.look() {
				r.changed()
			}
		}
	}
}

func (r *Reader) look() bool {
	files, err := os.ReadDir(r.dir)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if !r.bad {
			r.log.Warn("the sessions can't be read - is OVERWATCH_SESSIONS_DIR mounted?")
		}
		r.bad = true
		was := len(r.cur) > 0
		r.cur = nil
		return was
	}
	r.bad = false
	var out []Session
	for _, f := range files {
		if len(out) == maxFiles {
			break
		}
		if !f.Type().IsRegular() || filepath.Ext(f.Name()) != ".json" || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		if s, ok := read(filepath.Join(r.dir, f.Name())); ok && (s.Boot == "" || r.boot == "" || s.Boot == r.boot) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Session) int { return strings.Compare(a.ID, b.ID) })
	if reflect.DeepEqual(out, r.cur) {
		return false
	}
	r.cur = out
	return true
}

// read is one file, and false when it isn't a session's: a file caught half-written is there again a second later.
func read(path string) (Session, bool) {
	f, err := os.Open(path) //nolint:gosec // a file in the directory the settings name
	if err != nil {
		return Session{}, false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	var s Session
	if err != nil || len(b) > maxSize || json.Unmarshal(b, &s) != nil || s.ID == "" || !slices.Contains([]string{Busy, Idle, Waiting}, s.State) {
		return Session{}, false
	}
	if l := []rune(s.Last); len(l) > maxLast {
		s.Last = string(l[:maxLast]) + "…"
	}
	return s, true
}
