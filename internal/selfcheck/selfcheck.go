// Package selfcheck is overwatch check's view of the setup: which repos can be read and why not, whether they are
// mounted at the same path as on your machine, whether file events can arrive and whether the sync targets answer.
// It reads and asks, and changes nothing - the repos are read-only to it.
package selfcheck

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
)

// Level says how a line reads: ok, a warning that leaves overwatch working, or a failure that leaves a part blank.
type Level string

const (
	OK   Level = "ok"
	Warn Level = "warning"
	Fail Level = "problem"
)

// Line is one result.
type Line struct {
	Level Level
	Text  string
}

// Report is every result, in order.
type Report struct{ Lines []Line }

// Failed reports whether any line is a failure.
func (r Report) Failed() bool {
	for _, l := range r.Lines {
		if l.Level == Fail {
			return true
		}
	}
	return false
}

func (r *Report) add(l Level, format string, args ...any) {
	r.Lines = append(r.Lines, Line{Level: l, Text: fmt.Sprintf(format, args...)})
}

// Options are the slow or interactive parts.
type Options struct {
	// Events waits this long for a file event - while someone saves a doc - instead of only setting up the watches.
	Events time.Duration
	// Client reaches the sync targets; nil uses a client with a 5 s timeout.
	Client *http.Client
}

// Run checks the setup cfg describes.
func Run(ctx context.Context, cfg *repoconfig.Config, o Options) Report {
	var r Report
	snap := repos.Discover(cfg)
	byRepo := map[string][]*repos.Checkout{}
	for _, c := range snap.Checkouts {
		byRepo[c.Repo] = append(byRepo[c.Repo], c)
	}
	projects := map[string]int{}
	drafts := map[string]int{}
	for _, p := range snap.Projects {
		projects[p.Repo]++
		if p.Draft() {
			drafts[p.Repo]++
		}
	}
	for _, repo := range cfg.Repos {
		cs := byRepo[repo.Name]
		if len(cs) == 0 {
			if entries, err := os.ReadDir(repo.Path); err == nil && len(entries) == 0 {
				// an empty folder where a repo should be is usually a submodule nobody filled in
				r.add(Fail, "%s: %s is an empty folder - a submodule that was never filled in? git submodule update --init in the repo that holds it", repo.Name, repo.Path)
				continue
			}
			r.add(Fail, "%s: can't be read - see the warnings below; is %s mounted into the container?", repo.Name, repo.Path)
			continue
		}
		r.add(OK, "%s: %d checkout(s) (%d worktree(s)), %d project(s)%s", repo.Name, len(cs), len(cs)-1, projects[repo.Name], draftNote(drafts[repo.Name]))
	}
	for _, w := range snap.Warnings {
		r.add(Warn, "%s", w)
	}
	projectsRead(&r, cfg, snap)
	watches(ctx, &r, snap, o.Events)
	targets(ctx, &r, cfg.Targets, o.Client)
	return r
}

func draftNote(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", %d of them draft(s) only in a worktree", n)
}

// watches sets up a watch on every directory that holds a doc, as the live view will, and - with Events set - waits
// for an event. The repos are read-only to overwatch, so it can't make one itself.
func watches(ctx context.Context, r *Report, snap *repos.Snapshot, wait time.Duration) {
	dirs := map[string]bool{}
	for _, p := range snap.Projects {
		for _, v := range p.Versions {
			for _, d := range v.Docs {
				dirs[filepath.Dir(filepath.Join(v.Checkout.Path, filepath.FromSlash(d.Rel)))] = true
			}
		}
	}
	if len(dirs) == 0 {
		return
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		r.add(Warn, "file events: can't watch here (%v) - set OVERWATCH_POLL_INTERVAL=2s to poll instead", err)
		return
	}
	defer func() { _ = w.Close() }()
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	sort.Strings(list)
	for _, d := range list {
		if err := w.Add(d); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			r.add(Warn, "file events: can't watch %d directories (%v) - raise fs.inotify.max_user_watches or set OVERWATCH_POLL_INTERVAL=2s", len(list), err)
			return
		}
	}
	if wait <= 0 {
		r.add(OK, "file events: watching %d directories; to see an event arrive, run overwatch check --events and save a doc", len(list))
		return
	}
	fmt.Fprintf(os.Stderr, "overwatch: watching %d directories - save any doc now (waiting %s)...\n", len(list), wait)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case e := <-w.Events:
			if e.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) != 0 {
				r.add(OK, "file events arrive: %s changed", filepath.Base(e.Name))
				return
			}
		case err := <-w.Errors:
			r.add(Warn, "file events: the watch failed (%v) - set OVERWATCH_POLL_INTERVAL=2s", err)
			return
		case <-timer.C:
			r.add(Warn, "file events: none in %s - if a doc was saved, events don't reach Overwatch here (common with Docker Desktop on macOS or Windows); set OVERWATCH_POLL_INTERVAL=2s", wait)
			return
		case <-ctx.Done():
			return
		}
	}
}

// targets asks each sync target's URL whether it answers - without the token, which it never sends here - and checks
// the token file is there and private.
func targets(ctx context.Context, r *Report, ts []repoconfig.Target, client *http.Client) {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	for _, t := range ts {
		st, err := os.Stat(t.TokenFile)
		switch {
		case err != nil:
			r.add(Fail, "sync target %s: no token file at %s - mount it read-only", t.Name, t.TokenFile)
		case st.Size() == 0:
			r.add(Fail, "sync target %s: the token file %s is empty", t.Name, t.TokenFile)
		case st.Mode().Perm()&0o004 != 0:
			r.add(Warn, "sync target %s: anyone on this machine can read %s - chmod 600 it", t.Name, t.TokenFile)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
		if err != nil {
			r.add(Fail, "sync target %s: %v", t.Name, err)
			continue
		}
		res, err := client.Do(req)
		if err != nil {
			r.add(Fail, "sync target %s: no answer from %s (%v)", t.Name, req.URL.Host, err)
			continue
		}
		_ = res.Body.Close()
		// any HTTP answer means it is reachable; without the token a receiver is expected to refuse
		r.add(OK, "sync target %s: %s answers (%d)", t.Name, req.URL.Host, res.StatusCode)
	}
}
