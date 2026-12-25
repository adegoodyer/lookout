package http

import (
	"net/http"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/docs"
)

// mine is a step marked as the reader's own, still open.
type mine struct {
	P     *board.Project
	Phase string
	Step  docs.Step
	URL   string
}

type yoursPage struct {
	Now    []mine // the project's next step: it waits for this
	Soon   []mine // further on in the phase it is in
	Later  []mine
	Total  int
	Repos  bool
	Word   string
	Notice string
	Feed   feed
}

// yours is the home page. It lists every open step marked as the reader's own, in the default version of each project.
func (s *Server) yours(w http.ResponseWriter, _ *http.Request) {
	p := s.livePage("Next steps")
	b := s.opts.Boards.Current()
	out := yoursPage{Repos: len(b.Repos) > 1, Word: s.opts.Yours, Notice: s.opts.Boards.Notice(), Feed: s.feed(b, onOverview, nil)}
	for _, pr := range b.Projects {
		v := pr.Default()
		if v == nil || v.Summary.Next == nil {
			continue
		}
		next := v.Summary.Next.Anchor
		current := false
		for _, ph := range v.Roadmap.Phases {
			was := current
			for _, st := range ph.Steps {
				current = current || st.Anchor == next
				if !st.Yours || !st.Open() {
					continue
				}
				m := mine{P: pr, Phase: ph.Title, Step: st, URL: board.PageURL(pr, v, "") + "#" + st.Anchor}
				switch {
				case st.Anchor == next:
					out.Now = append(out.Now, m)
				case !was:
					out.Soon = append(out.Soon, m)
				default:
					out.Later = append(out.Later, m)
				}
				out.Total++
			}
		}
	}
	p.Data = out
	s.render(w, "yours", p)
}
