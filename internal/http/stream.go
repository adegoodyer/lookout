package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// heartbeat keeps a quiet stream open through proxies and finds out when the browser has gone.
const heartbeat = 15 * time.Second

// newBoot names this run of the server, so a page left open across a restart knows its board number means nothing now.
func newBoot() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b) // never fails (crypto/rand panics instead)
	return hex.EncodeToString(b)
}

// position is where the board is: this run and the board's number. Pages carry it and the stream's event ids are it.
func (s *Server) position() string {
	return s.boot + "-" + strconv.FormatUint(s.opts.Boards.Seq(), 10)
}

// events is the live stream: a "board" event each time a page could look different, which makes the open page fetch
// itself again. A page that is behind - it missed a change while hidden, or overwatch restarted - gets one at once.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// the server's timeouts are for ordinary requests; this one stays open, on this route alone
	if rc.SetWriteDeadline(time.Time{}) != nil || rc.SetReadDeadline(time.Time{}) != nil {
		http.Error(w, "streaming isn't supported here", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx would hold events back

	changed, done := s.opts.Boards.Subscribe()
	defer done()
	s.clients.Inc()
	defer s.clients.Dec()

	seen := r.Header.Get("Last-Event-ID") // set by the browser when it reconnects
	if seen == "" {
		seen = r.URL.Query().Get("seen") // set by the page
	}
	if _, err := fmt.Fprint(w, "retry: 2000\n\n"); err != nil {
		return
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for {
		if at := s.position(); at != seen {
			if _, err := fmt.Fprintf(w, "id: %s\nevent: board\ndata: %s\n\n", at, at); err != nil {
				return
			}
			seen = at
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.stopped:
			return
		case <-changed:
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": still here\n\n"); err != nil {
				return
			}
		}
	}
}
