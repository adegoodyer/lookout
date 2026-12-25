package http

import (
	"bytes"
	"errors"
	"net/http"
	"sync"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/search"
)

const (
	maxSearchBody  = 4 << 10
	maxSearchQuery = 200 // longer than anyone types; the rest is ignored
)

// index is the search index of the board it was last asked about, made when a search first needs it: a board that
// changes ten times while nobody searches costs nothing.
type index struct {
	mu    sync.Mutex
	board *board.Board
	made  *search.Index
}

func (x *index) of(b *board.Board) *search.Index {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.board != b {
		x.board, x.made = b, search.New(b)
	}
	return x.made
}

func (s *Server) find(q, in string) search.Results {
	if len(q) > maxSearchQuery {
		q = q[:maxSearchQuery]
	}
	return s.found.of(s.opts.Boards.Current()).Find(q, in)
}

// searchPage is the results as a page of their own, which needs no JavaScript.
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	p := s.page("Search")
	p.Data = s.find(r.URL.Query().Get("q"), "")
	s.render(w, "search", p)
}

// searchResults is the same results for the palette. It is a POST so what is typed stays out of URLs and history.
func (s *Server) searchResults(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSearchBody)
	if err := r.ParseForm(); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "that search is too long - 4 KB is the most Overwatch reads", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "the search couldn't be read", http.StatusBadRequest)
		return
	}
	var b bytes.Buffer
	if err := s.pages["search"].ExecuteTemplate(&b, "palette-results", s.find(r.PostForm.Get("q"), r.PostForm.Get("in"))); err != nil {
		s.opts.Log.Error("render", "page", "palette", "error", err.Error())
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b.Bytes())
}
