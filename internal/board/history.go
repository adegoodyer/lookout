package board

import (
	"fmt"
	"slices"
	"time"

	"github.com/adegoodyer/overwatch/internal/statefile"
)

// MaxKept is how many events a saved feed holds at most, however long they are kept: about 2 MB.
const MaxKept = 10_000

// DefaultDays is how long a saved feed keeps its events until the reader chooses.
const DefaultDays = 90

// KeepChoices are the days the reader can choose from; 0 keeps events until there are MaxKept.
var KeepChoices = []int{7, 30, 90, 365, 0}

// history is the feed as it is saved.
type history struct {
	Days   int     `json:"days"`
	LastID uint64  `json:"last_id"`
	Events []Event `json:"events"`
}

// Remember reads the feed saved at path and saves it there from now on. Call it before Run.
func (l *Live) Remember(path string) error {
	h := history{Days: DefaultDays}
	err := statefile.Load(path, &h)
	if !slices.Contains(KeepChoices, h.Days) {
		h.Days = DefaultDays
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path, l.days, l.lastID = path, h.Days, h.LastID
	l.feed = unexpired(h.Events, h.Days, time.Now())
	return err
}

// KeepDays is how many days events are kept, 0 for no limit; saved is false when the feed is only in memory.
func (l *Live) KeepDays() (days int, saved bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.days, l.path != ""
}

// SetKeepDays changes how long events are kept and drops those that are older.
func (l *Live) SetKeepDays(days int) error {
	if !slices.Contains(KeepChoices, days) {
		return fmt.Errorf("%d isn't one of the choices", days)
	}
	l.mu.Lock()
	l.days = days
	l.feed = unexpired(l.feed, days, time.Now())
	l.seq++
	l.tell()
	l.mu.Unlock()
	return l.save()
}

// expire drops the events that have become too old and says whether there were any; the caller holds the lock.
func (l *Live) expire(now time.Time) bool {
	kept := unexpired(l.feed, l.days, now)
	gone := len(kept) < len(l.feed)
	l.feed = kept
	return gone
}

// unexpired is the events younger than days. They are newest first, so the old ones are at the end.
func unexpired(events []Event, days int, now time.Time) []Event {
	if days == 0 {
		return events
	}
	oldest := now.AddDate(0, 0, -days)
	if i := slices.IndexFunc(events, func(e Event) bool { return e.Time.Before(oldest) }); i >= 0 {
		return events[:i:i]
	}
	return events
}

// save writes the feed, when it has somewhere to go.
func (l *Live) save() error {
	l.saving.Lock() // before the copy is taken, so an older one never replaces a newer one
	defer l.saving.Unlock()
	l.mu.Lock()
	path, h := l.path, history{Days: l.days, LastID: l.lastID, Events: l.feed}
	l.mu.Unlock()
	if path == "" {
		return nil
	}
	return statefile.Save(path, h)
}
