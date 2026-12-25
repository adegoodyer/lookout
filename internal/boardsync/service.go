package boardsync

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// Boards is where the service gets the current board and hears that it changed - *board.Live.
type Boards interface {
	Current() *board.Board
	Subscribe() (changed <-chan struct{}, done func())
}

// Timing is how long the service waits for things. The tests shorten it.
type Timing struct {
	Settle   time.Duration // after a project's last change, before it is sent
	Check    time.Duration // between two rounds of asking what a target keeps and sending all of it
	Timeout  time.Duration // for one request
	RetryMin time.Duration // after a first failure; doubles up to RetryMax
	RetryMax time.Duration
}

// DefaultTiming is what docs/board-sync.md promises a receiver.
var DefaultTiming = Timing{Settle: 5 * time.Second, Check: 10 * time.Minute, Timeout: 10 * time.Second, RetryMin: 30 * time.Second, RetryMax: 10 * time.Minute}

// Options are what the service needs.
type Options struct {
	Config  *repoconfig.Config
	Boards  Boards
	Self    string // overwatch's own address, for the links on cards; "" links to GitHub
	Log     *slog.Logger
	Changed func() // a project's sync status changed, so pages that show it are out of date
	Timing  Timing
}

// Action is something a person asked for on a project's page.
type Action string

// The actions.
const (
	Export Action = "export"
	Sync   Action = "sync"
	Unbind Action = "unbind"
)

// Status is how a project stands with one target.
type Status struct {
	Target  string
	Known   bool   // the target has said which boards it keeps
	Bound   bool   // this project's is one of them
	URL     string // the board's page there
	Doing   Action // asked for and not finished
	Synced  time.Time
	Problem string    // what went wrong last, until something works
	Retry   time.Time // when it is tried again
	Note    string    // what happened, when it isn't a problem to fix
}

// Service keeps every bound project's board in step, one worker to a target so that a slow one holds up no other.
type Service struct {
	workers []*worker
	runs    *prometheus.CounterVec
}

// New returns nil when the config has no target: then nothing runs and nothing is sent.
func New(o Options) *Service {
	if len(o.Config.Targets) == 0 {
		return nil
	}
	if o.Timing == (Timing{}) {
		o.Timing = DefaultTiming
	}
	branches := map[string]string{}
	for _, r := range o.Config.Repos {
		branches[r.Name] = r.DefaultBranch
	}
	s := &Service{runs: prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "overwatch_sync_runs_total", Help: "Boards sent to sync targets, by result: changed, unchanged or failed.",
	}, []string{"target", "result"})}
	for _, t := range o.Config.Targets {
		for _, result := range []string{"changed", "unchanged", "failed"} {
			s.runs.WithLabelValues(t.Name, result)
		}
		s.workers = append(s.workers, &worker{o: o, name: t.Name, client: newClient(t, o.Timing.Timeout), branches: branches,
			runs: s.runs, wake: make(chan struct{}, 1), states: map[key]*state{}})
	}
	return s
}

// Metrics is the service's own counter.
func (s *Service) Metrics() prometheus.Collector { return s.runs }

// Run syncs until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, w := range s.workers {
		wg.Go(func() { w.run(ctx) })
	}
	wg.Wait()
}

// Status is how a project stands with each target, in the config's order.
func (s *Service) Status(repo, project string) []Status {
	out := make([]Status, len(s.workers))
	for i, w := range s.workers {
		out[i] = w.status(key{repo, project})
	}
	return out
}

// Ask queues an action and returns at once; the project's page shows how it goes. It is false for an unknown target.
func (s *Service) Ask(target, repo, project string, a Action) bool {
	for _, w := range s.workers {
		if w.name == target {
			w.ask(key{repo, project}, a)
			return true
		}
	}
	return false
}

type key struct{ repo, project string }

type state struct {
	bound   bool
	url     string
	asked   Action    // waiting for the worker
	doing   Action    // being sent
	due     time.Time // when to send next; zero when there is nothing to send
	wait    time.Duration
	seen    [sha256.Size]byte // the board last looked at, to notice a change
	synced  time.Time
	problem string
	note    string
}

type worker struct {
	o        Options
	name     string
	client   *client
	branches map[string]string
	runs     *prometheus.CounterVec
	wake     chan struct{}

	mu      sync.Mutex
	states  map[key]*state
	known   bool      // the target has listed its boards at least once
	check   time.Time // when to ask for the list again
	hold    time.Time // the target failed: nothing is sent before this unless a person asks
	wait    time.Duration
	problem string // why it is held
}

func (w *worker) state(k key) *state {
	s := w.states[k]
	if s == nil {
		s = &state{}
		w.states[k] = s
	}
	return s
}

func (w *worker) status(k key) Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := Status{Target: w.name, Known: w.known}
	s := w.states[k]
	if s == nil {
		s = &state{}
	}
	out.Bound, out.URL, out.Synced, out.Problem, out.Note, out.Doing = s.bound, s.url, s.synced, s.problem, s.note, s.asked
	out.Known = out.Known || s.bound
	if out.Doing == "" {
		out.Doing = s.doing
	}
	if s.bound || !out.Known {
		if out.Problem == "" {
			out.Problem = w.problem
		}
		if out.Problem != "" {
			out.Retry = s.due
			if w.hold.After(out.Retry) {
				out.Retry = w.hold
			}
		}
	}
	return out
}

func (w *worker) ask(k key, a Action) {
	w.mu.Lock()
	w.state(k).asked = a
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
	w.o.Changed()
}

func (w *worker) run(ctx context.Context) {
	changed, done := w.o.Boards.Subscribe()
	defer done()
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
			w.look()
		case <-w.wake:
		case <-t.C:
		}
		if job := w.next(); job != nil {
			job(ctx)
			if ctx.Err() != nil {
				return
			}
			w.o.Changed()
		}
		t.Reset(w.idle())
	}
}

// look notices which bound projects' boards would now be different. Each is sent once its docs have been left alone for
// a moment, so an agent halfway through an edit doesn't send every save.
func (w *worker) look() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, s := range w.states {
		if !s.bound {
			continue
		}
		if sum := w.sum(k); sum != s.seen {
			s.seen, s.due, s.wait = sum, time.Now().Add(w.o.Timing.Settle), 0
		}
	}
}

func (w *worker) sum(k key) [sha256.Size]byte {
	body, err := w.make(k)
	if err != nil {
		return sha256.Sum256([]byte(err.Error()))
	}
	return sha256.Sum256(body)
}

func (w *worker) make(k key) ([]byte, error) {
	p := w.o.Boards.Current().Project(k.repo, k.project)
	if p == nil {
		return nil, errors.New("the project isn't in the repo any more")
	}
	// a detached main checkout is how a submodule looks, and has no other branch to be on
	if want := w.branches[k.repo]; p.Main != nil && p.Main.Branch != "" && p.Main.Branch != want {
		return nil, errors.New("the main checkout is on " + p.Main.Branch + ", not " + want + ", so nothing is sent until it is back")
	}
	d, err := Make(p, w.o.Self)
	if err != nil {
		return nil, err
	}
	return d.encode()
}

// next picks what to do now: what a person asked for, then the list of boards, then the boards that are due.
func (w *worker) next() func(context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	for k, s := range w.states {
		if a := s.asked; a != "" {
			s.asked = ""
			if a == Sync && !w.known && !s.bound {
				return w.list // "Try again" before the target has ever answered
			}
			s.doing = a
			if a == Unbind {
				return func(ctx context.Context) { w.unbind(ctx, k) }
			}
			return func(ctx context.Context) { w.send(ctx, k, a == Export) }
		}
	}
	if now.Before(w.hold) {
		return nil
	}
	if !now.Before(w.check) {
		return w.list
	}
	for k, s := range w.states {
		if s.bound && !s.due.IsZero() && !now.Before(s.due) {
			return func(ctx context.Context) { w.send(ctx, k, false) }
		}
	}
	return nil
}

// idle is how long until next could have something to do.
func (w *worker) idle() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := w.check
	for _, s := range w.states {
		if s.asked != "" {
			return 0
		}
		if s.bound && !s.due.IsZero() && s.due.Before(at) {
			at = s.due
		}
	}
	if w.hold.After(at) {
		at = w.hold
	}
	return max(time.Until(at), 0)
}

// list asks the target which boards it keeps, which is the only record of what is bound, and has every one sent.
func (w *worker) list(ctx context.Context) {
	have, f := w.client.list(ctx)
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if f != nil {
		w.failed(f)
		return
	}
	w.worked()
	now := time.Now()
	w.known, w.check = true, now.Add(w.o.Timing.Check)
	for _, p := range w.o.Boards.Current().Projects {
		id, ok := boardID(p.Repo, p.Name)
		u, kept := have[id]
		k := key{p.Repo, p.Name}
		switch {
		case ok && kept:
			s := w.state(k)
			s.bound, s.url, s.note = true, u, ""
			s.due, s.seen = now, w.sum(k)
		case w.states[k] != nil && w.states[k].bound:
			w.released(w.states[k])
		}
	}
}

func (w *worker) send(ctx context.Context, k key, export bool) {
	body, err := w.make(k)
	id, ok := boardID(k.repo, k.project)
	if err == nil && !ok {
		err = errors.New("the project's name has characters a board's id can't have")
	}
	var r result
	var f *failure
	if err == nil {
		r, f = w.client.put(ctx, id, body, export)
	}
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.state(k)
	s.doing = ""
	switch {
	case err != nil: // nothing was sent; the docs have to change first
		s.problem, s.due = err.Error(), time.Time{}
	case f == nil:
		w.worked()
		s.bound, s.synced, s.due, s.wait, s.problem, s.note = true, time.Now(), time.Time{}, 0, "", ""
		s.seen = sha256.Sum256(body)
		if r.URL != "" {
			s.url = r.URL
		}
		if r.Changed {
			w.runs.WithLabelValues(w.name, "changed").Inc()
			w.o.Log.Info("board synced", "target", w.name, "project", k.repo+"/"+k.project)
		} else {
			w.runs.WithLabelValues(w.name, "unchanged").Inc()
		}
		return
	case f.gone:
		w.worked()
		w.released(s)
	default:
		s.problem = f.text
		if f.target {
			w.failed(f)
			if export {
				w.check = w.hold // it may have been made all the same: the list will say
			} else {
				s.due = time.Now()
			}
		} else {
			w.o.Log.Warn("sync refused", "target", w.name, "project", k.repo+"/"+k.project, "reason", f.kind)
			if s.bound {
				s.wait = w.longer(s.wait)
				s.due = time.Now().Add(s.wait)
			}
		}
	}
	w.runs.WithLabelValues(w.name, "failed").Inc()
}

func (w *worker) unbind(ctx context.Context, k key) {
	id, _ := boardID(k.repo, k.project)
	f := w.client.stop(ctx, id)
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.state(k)
	s.doing = ""
	if f != nil {
		s.problem = "Unbinding failed: " + f.text
		if f.target {
			w.failed(f)
		}
		return
	}
	w.worked()
	*s = state{asked: s.asked, note: "Unbound. The board is still in " + w.name + ", as an ordinary one."}
	w.o.Log.Info("board unbound", "target", w.name, "project", k.repo+"/"+k.project)
}

// released is a board the target stopped keeping: deleted there, or unbound there.
func (w *worker) released(s *state) {
	*s = state{asked: s.asked, note: "The board was deleted or unbound in " + w.name + ", so Overwatch stopped sending it."}
	w.o.Log.Info("board no longer kept", "target", w.name)
}

func (w *worker) failed(f *failure) {
	w.wait = w.longer(w.wait)
	w.hold, w.problem = time.Now().Add(max(w.wait, f.wait)), f.text
	w.o.Log.Warn("sync target failed", "target", w.name, "reason", f.kind, "retry_in", time.Until(w.hold).Round(time.Second).String())
}

func (w *worker) worked() { w.hold, w.wait, w.problem = time.Time{}, 0, "" }

func (w *worker) longer(d time.Duration) time.Duration {
	return min(max(2*d, w.o.Timing.RetryMin), w.o.Timing.RetryMax)
}
