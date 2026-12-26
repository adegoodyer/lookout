// Package prompts passes Claude Code's permission prompts to the home page and the reader's answers back. The hook
// (hooks/claude-sessions.py) writes a file per open prompt to <dir>/asked, touches it every second while it waits and
// looks for the answer in <dir>/answers. The prompt stays open in Claude Code too, and the first answer counts.
package prompts

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/adegoodyer/overwatch/internal/statefile"
)

const (
	every    = 500 * time.Millisecond
	stale    = 10 * time.Second // a hook that stopped touching its file is gone, and so is its prompt
	maxFiles = 100
	maxSize  = 256 << 10
)

// Prompt is one permission Claude Code is waiting for.
type Prompt struct {
	ID        string     `json:"id"`
	Session   string     `json:"session"`
	Tool      string     `json:"tool"`
	Fields    []Field    `json:"fields"`    // all of what the tool was given, never shortened
	TooLong   bool       `json:"too_long"`  // Fields were left out, so it can't be allowed from here
	Questions []Question `json:"questions"` // what Claude's question tool asks; empty for a permission
	Agent     bool       `json:"agent"`     // one of the session's agents asks
	Since     time.Time  `json:"since"`
}

// Field is one thing the tool was given.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Question is one question with the options Claude offers.
type Question struct {
	Question string   `json:"question"`
	Header   string   `json:"header"`
	Multi    bool     `json:"multi"` // several options can be picked
	Options  []Option `json:"options"`
}

// Option is one answer Claude offers.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview"`
}

// Reply answers one question: options by their place in the list, words of the reader's own, or both when several can
// be picked.
type Reply struct {
	Picks []int
	Text  string
}

func (q Question) fits(r Reply) bool {
	for i, p := range r.Picks {
		if p < 0 || p >= len(q.Options) || slices.Contains(r.Picks[:i], p) {
			return false
		}
	}
	n := len(r.Picks)
	if r.Text != "" {
		n++
	}
	return n == 1 || q.Multi && n > 1
}

// Reader keeps the open prompts up to date.
type Reader struct {
	dir     string
	log     *slog.Logger
	changed func()

	mu       sync.Mutex
	cur      []Prompt
	answered map[string]bool // answered here, and not yet taken away by the hook
	bad      bool
}

// New reads the prompts once. changed is called whenever a later look finds them different.
func New(dir string, log *slog.Logger, changed func()) *Reader {
	r := &Reader{dir: dir, log: log, changed: changed, answered: map[string]bool{}}
	r.look()
	return r
}

// Current is the prompts nobody has answered, oldest first.
func (r *Reader) Current() []Prompt {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(r.cur), func(p Prompt) bool { return r.answered[p.ID] })
}

// Answer allows or denies a prompt, once. It says false when the prompt is no longer open or can't be allowed here.
func (r *Reader) Answer(id string, allow bool) (bool, error) {
	return r.give(id, map[string]any{"id": id, "allow": allow}, func(p Prompt) bool {
		return len(p.Questions) == 0 && (!allow || !p.TooLong)
	})
}

// Reply answers a prompt's questions, once, with one reply for each. It says false when the prompt is no longer open or
// the replies don't fit its questions.
func (r *Reader) Reply(id string, replies []Reply) (bool, error) {
	picks, texts := make([][]int, len(replies)), make([]string, len(replies))
	for i, one := range replies {
		picks[i], texts[i] = append([]int{}, one.Picks...), one.Text
	}
	return r.give(id, map[string]any{"id": id, "picks": picks, "texts": texts}, func(p Prompt) bool {
		if len(p.Questions) == 0 || len(p.Questions) != len(replies) {
			return false
		}
		for i, q := range p.Questions {
			if !q.fits(replies[i]) {
				return false
			}
		}
		return true
	})
}

// give leaves an answer for the hook when the prompt is still open and the answer fits it.
func (r *Reader) give(id string, answer map[string]any, fits func(Prompt) bool) (bool, error) {
	r.look() // it may have been answered in Claude Code a moment ago
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.cur, func(p Prompt) bool { return p.ID == id })
	if i < 0 || r.answered[id] || !fits(r.cur[i]) {
		return false, nil
	}
	err := statefile.Save(filepath.Join(r.dir, "answers", id+".json"), answer)
	if err != nil {
		return false, err
	}
	r.answered[id] = true
	return true, nil
}

// Run looks again and again until ctx ends.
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
	dir := filepath.Join(r.dir, "asked")
	files, err := os.ReadDir(dir)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil && !r.bad {
		r.log.Warn("the permission prompts can't be read - is OVERWATCH_PROMPTS_DIR mounted, with asked and answers in it?")
	}
	r.bad = err != nil
	var out []Prompt
	for _, f := range files {
		if len(out) == maxFiles {
			break
		}
		if p, ok := read(dir, f); ok {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Prompt) int {
		if c := a.Since.Compare(b.Since); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	for id := range r.answered {
		if !slices.ContainsFunc(out, func(p Prompt) bool { return p.ID == id }) {
			delete(r.answered, id)
		}
	}
	if reflect.DeepEqual(out, r.cur) {
		return false
	}
	r.cur = out
	return true
}

var safeID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func read(dir string, e os.DirEntry) (Prompt, bool) {
	id, isJSON := strings.CutSuffix(e.Name(), ".json")
	if !isJSON || !safeID.MatchString(id) || !e.Type().IsRegular() {
		return Prompt{}, false
	}
	f, err := os.Open(filepath.Join(dir, e.Name())) //nolint:gosec // a checked name in the folder the settings name
	if err != nil {
		return Prompt{}, false
	}
	defer func() { _ = f.Close() }()
	i, err := f.Stat()
	if err != nil || time.Since(i.ModTime()) > stale || i.Size() > maxSize {
		return Prompt{}, false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSize))
	var p Prompt
	if err != nil || json.Unmarshal(b, &p) != nil || p.ID != id || p.Session == "" || p.Tool == "" {
		return Prompt{}, false
	}
	return p, true
}
