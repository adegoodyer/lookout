package sessions

import (
	"slices"
	"time"

	"github.com/adegoodyer/overwatch/internal/statefile"
)

// Remember reads the dismissed sessions saved at path and saves them there from now on. Call it before Run.
func (r *Reader) Remember(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.path = path
	return statefile.Load(path, &r.dismissed)
}

// Dismiss takes a session off the page until it next does something, and says whether there was such a session. Claude
// Code can keep a session running after its tab was closed, and nothing in its files says which ones.
func (r *Reader) Dismiss(id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.cur, func(s Session) bool { return s.ID == id && s.State != Busy && (s.State == Waiting || s.Running == 0) })
	if i < 0 {
		return false, nil
	}
	kept := map[string]time.Time{id: r.cur[i].Since}
	for _, s := range r.cur { // those of sessions that have ended are forgotten
		if at, ok := r.dismissed[s.ID]; ok && s.ID != id {
			kept[s.ID] = at
		}
	}
	r.dismissed = kept
	if r.path == "" {
		return true, nil
	}
	return true, statefile.Save(r.path, kept)
}
