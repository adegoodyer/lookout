// Package board is what the pages show: every project, each version of it (the main checkout and each worktree that
// has it), its docs parsed and rendered, and a summary row. It is built from the repos in one pass and swapped in
// whole, so a page never sees half of a build.
package board

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/overwatch/internal/checks"
	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/render"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
)

// MainCheckout is the main checkout's name in URLs; a worktree's is its directory name.
const MainCheckout = "main"

// Board is one build.
type Board struct {
	Built     time.Time
	Took      time.Duration
	Projects  []*Project
	Repos     []string
	Warnings  []string
	Checkouts []*repos.Checkout
	Watch     []string // the directories whose files decide what a board shows
	images    map[string]image
}

type image struct {
	root    string
	exclude []string
}

// Project is a project with its versions.
type Project struct {
	ID, Repo, Name string
	Main           *View   // nil for a draft
	Worktrees      []*View // the worktree versions that differ from the default branch
}

// Draft is a project that exists only in worktrees.
func (p *Project) Draft() bool { return p.Main == nil }

// Default is the version a page shows first: the main one, or a draft's first worktree.
func (p *Project) Default() *View {
	if p.Main != nil {
		return p.Main
	}
	if len(p.Worktrees) > 0 {
		return p.Worktrees[0]
	}
	return nil
}

// Version finds a version by its checkout's name; nil when the project has none there.
func (p *Project) Version(checkout string) *View {
	if checkout == "" || checkout == MainCheckout {
		return p.Default()
	}
	for _, v := range p.Worktrees {
		if v.Checkout == checkout {
			return v
		}
	}
	return nil
}

// View is a project as one checkout has it.
type View struct {
	Checkout string // MainCheckout or the worktree's name
	Dir      string // the project's directory, relative to the checkout
	Branch   string
	Worktree bool
	Changed  []string // in a worktree, the docs it changed (repo-relative)

	Readme  docs.Readme
	Spec    docs.Spec
	UAT     docs.UAT
	Roadmap docs.Roadmap
	ADRs    []docs.ADR
	Docs    []*Doc // the tabs, in order: README, spec, UAT, roadmap, then each ADR

	Summary  Summary
	Modified time.Time        // when the last of its docs was saved; in a worktree, of those it changed
	Findings []checks.Finding // warnings first

	filePattern string
}

// Link opens a doc of this version where the repo is hosted, at a line, for steps, criteria and notes; "" when the config names no
// file pattern or the version is a worktree's, whose changes may not be there yet.
func (v *View) Link(kind string, line int) string {
	for _, d := range v.Docs {
		if d.Kind == kind {
			return v.LineURL(d, line)
		}
	}
	return ""
}

// LineURL is Link for one doc, which a decision record needs: there are many of that kind.
func (v *View) LineURL(d *Doc, line int) string {
	if v.filePattern == "" || v.Worktree {
		return ""
	}
	return render.FileLink(v.filePattern, d.Rel, line)
}

// Doc is one rendered doc.
type Doc struct {
	Key        string // readme, spec, uat, roadmap or adr-0004 - its tab's URL
	Kind       string
	Title      string
	Rel        string
	HTML       string
	Unreadable []docs.Unreadable
	Headings   []docs.Heading
	links      []docs.Link
	ADR        *docs.ADR // for a decision record
	Problem    string    // why it couldn't be shown at all: too large, refused
	Changed    bool
	FileURL    string // where the repo is hosted, when the config names a pattern
	Base       []byte // a changed doc as it was where the branch left the default branch; nil when it is new

	text string // a changed doc as it is now, for its diff; the others' text isn't kept
	sum  [32]byte
	read *built
}

// Text is a changed doc as it is now.
func (d *Doc) Text() string { return d.text }

// Modified is when any version of the project was last worked on.
func (p *Project) Modified() time.Time {
	var at time.Time
	for _, v := range append([]*View{p.Main}, p.Worktrees...) {
		if v != nil && v.Modified.After(at) {
			at = v.Modified
		}
	}
	return at
}

// Records are the decision records, in number order as they are in the folder.
func (v *View) Records() []*Doc {
	var out []*Doc
	for _, d := range v.Docs {
		if d.ADR != nil {
			out = append(out, d)
		}
	}
	return out
}

// Newest are the last n decision records, the newest first.
func (v *View) Newest(n int) []*Doc {
	all := v.Records()
	var out []*Doc
	for i := len(all) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, all[i])
	}
	return out
}

// DecisionDocs is everything in the decisions folder: the records, and any index or template beside them.
func (v *View) DecisionDocs() []*Doc {
	var out []*Doc
	for _, d := range v.Docs {
		if d.Kind == "adr" {
			out = append(out, d)
		}
	}
	return out
}

// DecisionsChanged says whether a worktree changed anything in the decisions folder.
func (v *View) DecisionsChanged() bool {
	for _, d := range v.DecisionDocs() {
		if d.Changed {
			return true
		}
	}
	return false
}

// Doc finds a tab by its key; nil when there is none.
func (v *View) Doc(key string) *Doc {
	for _, d := range v.Docs {
		if d.Key == key {
			return d
		}
	}
	return nil
}

// Summary is a project's row on the overview.
type Summary struct {
	Status                string
	Stage                 string     // what the status means: specification, building, live, retired or ""
	PhaseID, PhaseTitle   string     // the phase being worked on; empty when no steps are left
	Next                  *docs.Step // the step being worked on
	StepsDone, StepsTotal int
	UATDone, UATTotal     int
	ADRAccepted           int
	ADRProposed           int
	ADROther              int
	QuestionsOpen         int
	Unreadable            int
	Warnings              int // findings, by severity
	Infos                 int
}

// Image says whether a doc on this board shows rel in that checkout - the only images overwatch serves.
func (b *Board) Image(repo, checkout, rel string) (string, []string, bool) {
	im, ok := b.images[repo+"\x00"+checkout+"\x00"+rel]
	return im.root, im.exclude, ok
}

// Project finds a project by repo and name.
func (b *Board) Project(repo, name string) *Project {
	for _, p := range b.Projects {
		if p.Repo == repo && p.Name == name {
			return p
		}
	}
	return nil
}

// Build reads every configured repo into a board.
func Build(cfg *repoconfig.Config) *Board { return NewBuilder(cfg).Build() }

// Builder builds boards of one config, remembering between builds what hasn't changed on disk.
type Builder struct {
	anchors anchorCache
	cfg     *repoconfig.Config
	find    *repos.Finder
	docs    map[docID]*built // the last build's docs
	next    map[docID]*built // this one's, so docs that are gone are forgotten
}

// docID is a doc's place and contents, and the links it could hold: with all the same, it reads and renders the same.
type docID struct {
	repo, checkout, rel string
	sum                 [32]byte
	links               uint64
}

// built is a doc parsed and rendered.
type built struct {
	readme  docs.Readme
	spec    docs.Spec
	uat     docs.UAT
	roadmap docs.Roadmap
	adr     docs.ADR
	doc     Doc
	images  []string
}

// NewBuilder returns a Builder that remembers nothing yet: its first build reads everything.
func NewBuilder(cfg *repoconfig.Config) *Builder {
	return &Builder{cfg: cfg, find: repos.NewFinder(), docs: map[docID]*built{}}
}

// Build reads every configured repo into a board.
func (bl *Builder) Build() *Board {
	cfg := bl.cfg
	start := time.Now()
	snap := bl.find.Discover(cfg)
	b := &Board{Warnings: snap.Warnings, Checkouts: snap.Checkouts, Watch: snap.Watch, images: map[string]image{}}
	bl.next = map[docID]*built{}
	byRepo := map[string]repoconfig.Repo{}
	for _, r := range cfg.Repos {
		byRepo[r.Name] = r
		b.Repos = append(b.Repos, r.Name)
	}
	// which project owns each doc, per checkout, so a link to another project's doc opens it here
	owners := map[string]string{}
	for _, p := range snap.Projects {
		for _, v := range p.Versions {
			for _, d := range v.Docs {
				owners[p.Repo+"\x00"+checkoutName(v.Checkout)+"\x00"+d.Rel] = p.Name + "\x00" + docKey(d)
			}
		}
	}
	links := fingerprint(owners)
	// read, parse and render every doc to be shown, several at once
	ready := map[*repos.Version][]prepared{}
	var jobs []func()
	for _, p := range snap.Projects {
		r := byRepo[p.Repo]
		for _, v := range p.Versions {
			if !shown(v) {
				continue
			}
			ps := make([]prepared, len(v.Docs))
			ready[v] = ps
			for i, d := range v.Docs {
				jobs = append(jobs, func() { ps[i] = bl.prepare(r, v, d, owners, links) })
			}
		}
	}
	repos.Each(jobs)
	for _, p := range snap.Projects {
		r := byRepo[p.Repo]
		bp := &Project{ID: p.ID, Repo: p.Repo, Name: p.Name}
		for _, v := range p.Versions {
			if !shown(v) {
				continue
			}
			view := bl.view(b, r, v, ready[v])
			view.Dir = v.Dir
			if v.Checkout.Kind == repos.Main {
				bp.Main = view
			} else {
				bp.Worktrees = append(bp.Worktrees, view)
			}
		}
		if bp.Main != nil || len(bp.Worktrees) > 0 {
			b.Projects = append(b.Projects, bp)
		}
	}
	sort.SliceStable(b.Projects, func(i, j int) bool { return b.Projects[i].ID < b.Projects[j].ID })
	bl.check(b, snap)
	bl.docs, bl.next = bl.next, nil
	b.Built, b.Took = time.Now(), time.Since(start)
	return b
}

func checkoutName(c *repos.Checkout) string {
	if c.Kind == repos.Main {
		return MainCheckout
	}
	return c.Name
}

func docKey(d repos.Doc) string {
	if d.Kind == "adr" {
		if a := docs.ParseADR(d.Rel, nil); a.Number > 0 {
			return fmt.Sprintf("adr-%04d", a.Number)
		}
		return "adr-" + strings.TrimSuffix(path.Base(d.Rel), ".md")
	}
	return d.Kind
}

// resolver points a rendered doc's links and images at overwatch, or at GitHub through the file pattern.
type resolver struct {
	repo, checkout, pattern string
	owners                  map[string]string
	seen                    func(rel string)
}

func (r resolver) Image(rel string) string {
	r.seen(rel)
	return "/img/" + url.PathEscape(r.repo) + "/" + url.PathEscape(r.checkout) + "/" + escapePath(rel)
}

func (r resolver) Doc(rel, anchor string) string {
	owner, ok := r.owners[r.repo+"\x00"+r.checkout+"\x00"+rel]
	if !ok {
		return ""
	}
	name, key, _ := strings.Cut(owner, "\x00")
	u := "/p/" + url.PathEscape(r.repo) + "/" + url.PathEscape(name) + "/doc/" + key
	if r.checkout != MainCheckout {
		u += "?v=" + url.QueryEscape(r.checkout)
	}
	if anchor != "" {
		u += "#" + anchor
	}
	return u
}

func (r resolver) File(rel string) string { return render.FileLink(r.pattern, rel, 0) }

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// fingerprint sums up which docs can be linked to, whatever order the map gives them in.
func fingerprint(owners map[string]string) uint64 {
	var sum uint64
	for k, v := range owners {
		h := fnv.New64a()
		_, _ = h.Write([]byte(k + "\x00" + v))
		sum += h.Sum64()
	}
	return sum
}

// shown is whether a version has a page: a worktree's that is the same as the default branch has nothing to show apart.
func shown(v *repos.Version) bool {
	return v.Checkout.Kind != repos.Worktree || len(v.Changed) > 0
}

// prepared is a doc ready for its view.
type prepared struct {
	id  docID
	src []byte
	mod time.Time // when the file was saved
	x   *built
	err error
}

// prepare reads a doc and, unless the last build had the same one, parses and renders it. It only reads what the
// Builder remembers, so many can run at once.
func (bl *Builder) prepare(r repoconfig.Repo, v *repos.Version, d repos.Doc, owners map[string]string, links uint64) prepared {
	src, err := repos.ReadFile(v.Checkout.Path, d.Rel, r.Exclude)
	if err != nil {
		return prepared{err: err}
	}
	co := checkoutName(v.Checkout)
	id := docID{repo: r.Name, checkout: co, rel: d.Rel, sum: sha256.Sum256(src), links: links}
	x := bl.docs[id]
	if x == nil {
		x = bl.build(r, co, d, src, owners)
	}
	p := prepared{id: id, src: src, x: x}
	if st, err := os.Stat(filepath.Join(v.Checkout.Path, filepath.FromSlash(d.Rel))); err == nil {
		p.mod = st.ModTime()
	}
	return p
}

func (bl *Builder) view(b *Board, r repoconfig.Repo, v *repos.Version, ready []prepared) *View {
	co := checkoutName(v.Checkout)
	view := &View{Checkout: co, Branch: v.Checkout.Branch, Worktree: v.Checkout.Kind == repos.Worktree, Changed: v.Changed, filePattern: r.FileLink}
	for i, d := range v.Docs {
		src, x, id, err := ready[i].src, ready[i].x, ready[i].id, ready[i].err
		if err != nil {
			view.Docs = append(view.Docs, &Doc{Key: docKey(d), Kind: d.Kind, Rel: d.Rel, Title: title(d, nil), Problem: problem(err), Changed: contains(v.Changed, d.Rel)})
			continue
		}
		bl.next[id] = x
		if ready[i].mod.After(view.Modified) && (!view.Worktree || contains(v.Changed, d.Rel)) {
			view.Modified = ready[i].mod
		}
		switch d.Kind {
		case "readme":
			view.Readme = x.readme
		case "spec":
			view.Spec = x.spec
		case "uat":
			view.UAT = x.uat
		case "roadmap":
			view.Roadmap = x.roadmap
		case "adr":
			if x.adr.Number > 0 { // an index or a template beside the records has a tab but isn't a decision
				view.ADRs = append(view.ADRs, x.adr)
			}
		}
		for _, rel := range x.images {
			b.images[r.Name+"\x00"+co+"\x00"+rel] = image{root: v.Checkout.Path, exclude: r.Exclude}
		}
		doc := x.doc // a copy: whether it changed is this build's to say
		doc.Changed = contains(v.Changed, d.Rel)
		doc.Base, doc.sum, doc.read = v.Base[d.Rel], id.sum, x
		if doc.Changed {
			doc.text = string(src)
		}
		view.Docs = append(view.Docs, &doc)
	}
	view.Summary = summarise(view, bl.cfg.Vocabulary)
	return view
}

// parse reads one doc without rendering it.
func (bl *Builder) parse(d repos.Doc, src []byte) *built {
	x := &built{doc: Doc{Key: docKey(d), Kind: d.Kind, Rel: d.Rel, Title: title(d, src)}}
	x.doc.Headings, x.doc.links = docs.Headings(src), docs.Links(src)
	switch d.Kind {
	case "readme":
		x.readme = docs.ParseReadme(src, bl.cfg.Vocabulary)
		x.doc.Unreadable = x.readme.Unreadable
	case "spec":
		x.spec = docs.ParseSpec(src, bl.cfg.Vocabulary, docs.Place{Rel: d.Rel, Records: d.Records})
		x.doc.Unreadable = x.spec.Unreadable
	case "uat":
		x.uat = docs.ParseUAT(src, bl.cfg.Vocabulary)
		x.doc.Unreadable = x.uat.Unreadable
	case "roadmap":
		x.roadmap = docs.ParseRoadmap(src, bl.cfg.Vocabulary)
		x.doc.Unreadable = x.roadmap.Unreadable
	case "adr":
		x.adr = docs.ParseADR(d.Rel, src)
		x.doc.Unreadable = x.adr.Unreadable
		if x.adr.Number > 0 {
			x.doc.ADR = &x.adr
		}
	}
	return x
}

// build parses and renders one doc.
func (bl *Builder) build(r repoconfig.Repo, co string, d repos.Doc, src []byte, owners map[string]string) *built {
	x := bl.parse(d, src)
	if r.FileLink != "" && co == MainCheckout {
		x.doc.FileURL = render.FileLink(r.FileLink, d.Rel, 0)
	}
	res := resolver{repo: r.Name, checkout: co, pattern: r.FileLink, owners: owners, seen: func(rel string) { x.images = append(x.images, rel) }}
	if out, err := render.Render(src, d.Rel, res); err == nil {
		x.doc.HTML = string(out.HTML)
	} else {
		x.doc.Problem = "couldn't be rendered"
	}
	return x
}

func problem(err error) string {
	switch {
	case errors.Is(err, repos.ErrTooLarge):
		return fmt.Sprintf("too large to show (over %d MB)", repos.MaxDoc>>20)
	case errors.Is(err, repos.ErrRefused):
		return "not read - the never-read rules refuse it"
	default:
		return "couldn't be read"
	}
}

func title(d repos.Doc, src []byte) string {
	switch d.Kind {
	case "readme":
		return "README"
	case "spec":
		return "Specification"
	case "uat":
		return "Acceptance tests"
	case "roadmap":
		return "Roadmap"
	}
	if src != nil {
		if a := docs.ParseADR(d.Rel, src); a.Number > 0 {
			return fmt.Sprintf("ADR %04d", a.Number)
		}
	}
	return path.Base(d.Rel)
}

func summarise(v *View, words repoconfig.Vocabulary) Summary {
	s := Summary{Status: v.Readme.Status, Stage: words.Stage(v.Readme.Status)}
	s.StepsDone, s.StepsTotal = v.Roadmap.Progress()
	s.UATDone, s.UATTotal = v.UAT.Ticked()
	if i, j := v.Roadmap.Current(); i >= 0 {
		ph := v.Roadmap.Phases[i]
		s.Next, s.PhaseID, s.PhaseTitle = &ph.Steps[j], ph.ID, ph.Title
	}
	for _, a := range v.ADRs {
		switch a.Status {
		case "accepted":
			s.ADRAccepted++
		case "proposed":
			s.ADRProposed++
		default:
			s.ADROther++
		}
	}
	for _, q := range v.Spec.Questions {
		if !q.Closed {
			s.QuestionsOpen++
		}
	}
	for _, d := range v.Docs {
		s.Unreadable += len(d.Unreadable)
	}
	return s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
