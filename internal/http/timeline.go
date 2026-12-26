package http

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/sessions"
)

// spans are the lengths of the timeline to choose from, in hours. The first is the default.
var spans = []int{4, 1, 12}

// wide is how many units across a timeline is drawn, whatever its size on the page.
const wide = 1000.0

// bar is a stretch of a session's timeline. The page's script moves it as time passes, from the two moments.
type bar struct {
	State    string
	From, To time.Time // no To: it is still going
	X, Width string
}

// tick is a time along the top of the timeline.
type tick struct {
	Ago int // minutes
	At  time.Time
}

// scale is the timeline's length and its times.
type scale struct {
	Hours   int
	Now     time.Time
	Ticks   []tick
	Choices []choice
}

func newScale(r *http.Request) scale {
	out := scale{Hours: spans[0], Now: time.Now()}
	if h, err := strconv.Atoi(r.URL.Query().Get("hours")); err == nil && slices.Contains(spans, h) {
		out.Hours = h
	}
	for i := 4; i >= 0; i-- {
		ago := out.Hours * 60 * i / 4
		out.Ticks = append(out.Ticks, tick{Ago: ago, At: out.Now.Add(-time.Duration(ago) * time.Minute)})
	}
	for _, h := range []int{1, 4, 12} {
		value := strconv.Itoa(h)
		if h == spans[0] {
			value = ""
		}
		out.Choices = append(out.Choices, choice{strconv.Itoa(h) + " h", with(r, "hours", value), h == out.Hours})
	}
	return out
}

// bars is a session's timeline.
func (s scale) bars(w work) []bar {
	turns := w.Trail
	if now := w.lane(); len(turns) == 0 || turns[len(turns)-1].State != now {
		turns = append(slices.Clone(turns), sessions.Turn{State: now, At: w.Since})
	}
	length := time.Duration(s.Hours) * time.Hour
	start := s.Now.Add(-length)
	at := func(t time.Time) float64 {
		return min(wide, max(0, float64(t.Sub(start))/float64(length)*wide))
	}
	var out []bar
	for i, t := range turns {
		b := bar{State: t.State, From: t.At}
		end := s.Now
		if i+1 < len(turns) {
			b.To = turns[i+1].At
			end = b.To
		}
		if !end.After(start) || !slices.Contains([]string{sessions.Busy, sessions.Waiting, sessions.Idle}, t.State) {
			continue
		}
		x := at(t.At)
		b.X, b.Width = fmt.Sprintf("%.2f", x), fmt.Sprintf("%.2f", max(0, at(end)-x))
		out = append(out, b)
	}
	return out
}

// lane is what the session is doing now, as its timeline draws it.
func (w work) lane() string {
	switch {
	case w.Blocked():
		return sessions.Waiting
	case w.State == sessions.Busy || w.Running > 0:
		return sessions.Busy
	}
	return sessions.Idle
}

// told is the timeline in words, for a reader who can't see it.
func (s scale) told(w work) string {
	sum := map[string]time.Duration{}
	for _, b := range s.bars(w) {
		from, to := b.From, b.To
		if start := s.Now.Add(-time.Duration(s.Hours) * time.Hour); from.Before(start) {
			from = start
		}
		if to.IsZero() {
			to = s.Now
		}
		sum[b.State] += to.Sub(from)
	}
	var out []string
	for _, k := range []struct{ state, word string }{{sessions.Busy, "worked"}, {sessions.Waiting, "waited for you"}} {
		if m := int(sum[k.state].Minutes()); m > 0 {
			out = append(out, fmt.Sprintf("%s for %d min", k.word, m))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return fmt.Sprintf("In the last %d h it %s.", s.Hours, strings.Join(out, " and "))
}
