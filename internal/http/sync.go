package http

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/boardsync"
)

// Syncs keeps projects' boards in other apps in step - *boardsync.Service.
type Syncs interface {
	Status(repo, project string) []boardsync.Status
	Ask(target, repo, project string, a boardsync.Action) bool
	Metrics() prometheus.Collector
}

// syncAction queues what a button on a project's page asks for and goes back to the page, which shows how it goes. The
// request to the target can take ten seconds, so the browser doesn't wait for it.
func (s *Server) syncAction(a boardsync.Action) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.formOK(w, r) {
			return
		}
		p := s.opts.Boards.Current().Project(r.PathValue("repo"), r.PathValue("project"))
		if p == nil || p.Main == nil || !s.opts.Sync.Ask(r.PostForm.Get("target"), p.Repo, p.Name, a) {
			s.notFound(w, r)
			return
		}
		http.Redirect(w, r, board.PageURL(p, p.Main, "")+"#sync-h", http.StatusSeeOther)
	}
}
