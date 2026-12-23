// Package board is what the pages show: every project, each version of it (the main checkout and each worktree that
// has it), its docs parsed and rendered, and a summary row. It is built from the repos in one pass and swapped in
// whole, so a page never sees half of a build.
package board

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/adegoodyer/lookout/internal/docs"
	"github.com/adegoodyer/lookout/internal/render"
	"github.com/adegoodyer/lookout/internal/repoconfig"
	"github.com/adegoodyer/lookout/internal/repos"
)

// MainCheckout is the main checkout's name in URLs; a worktree's is its directory name.
const MainCheckout = "main"

// Board is one build.
type Board struct {
	Built    time.Time
	Took     time.Duration
	Projects []*Project
	Repos    []string
	Warnings []string
	images   map[string]image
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
	Branch   string
	Worktree bool
	Changed  []string // in a worktree, the docs it changed (repo-relative)

	Readme  docs.Readme
	Spec    docs.Spec
	UAT     docs.UAT
	Roadmap docs.Roadmap
	ADRs    []docs.ADR
	Docs    []*Doc // the tabs, in order: README, spec, UAT, roadmap, then each ADR

	Summary Summary

	filePattern string
}

// Link opens a doc of this version on GitHub at a line, for steps, criteria and notes; "" when the config names no
// file pattern or the version is a worktree's, whose changes GitHub may not have yet.
func (v *View) Link(kind string, line int) string {
	if v.filePattern == "" || v.Worktree {
		return ""
	}
	for _, d := range v.Docs {
		if d.Kind == kind {
			return render.FileLink(v.filePattern, d.Rel, line)
		}
	}
	return ""
}

// Doc is one rendered doc.
type Doc struct {
	Key        string // readme, spec, uat, roadmap or adr-0004 - its tab's URL
	Kind       string
	Title      string
	Rel        string
	HTML       string
	Unreadable []docs.Unreadable
	Problem    string // why it couldn't be shown at all: too large, refused
	Changed    bool
	FileURL    string // open on GitHub, when the config names a pattern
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
	PhaseID, PhaseTitle   string // the first phase with steps left; empty when none are left
	StepsDone, StepsTotal int
	UATDone, UATTotal     int
	ADRAccepted           int
	ADRProposed           int
	ADROther              int
	QuestionsOpen         int
	Unreadable            int
}

// Image says whether a doc on this board shows rel in that checkout - the only images lookout serves.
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
func Build(cfg *repoconfig.Config) *Board {
	start := time.Now()
	snap := repos.Discover(cfg)
	b := &Board{Warnings: snap.Warnings, images: map[string]image{}}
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
				owners[checkoutName(v.Checkout)+"\x00"+d.Rel] = p.Name + "\x00" + docKey(d)
			}
		}
	}
	for _, p := range snap.Projects {
		r := byRepo[p.Repo]
		bp := &Project{ID: p.ID, Repo: p.Repo, Name: p.Name}
		for _, v := range p.Versions {
			if v.Checkout.Kind == repos.Worktree && len(v.Changed) == 0 {
				continue // the same as the default branch: nothing to show apart
			}
			view := b.view(cfg, r, v, owners)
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

// resolver points a rendered doc's links and images at lookout, or at GitHub through the file pattern.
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
	owner, ok := r.owners[r.checkout+"\x00"+rel]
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

func (b *Board) view(cfg *repoconfig.Config, r repoconfig.Repo, v *repos.Version, owners map[string]string) *View {
	co := checkoutName(v.Checkout)
	view := &View{Checkout: co, Branch: v.Checkout.Branch, Worktree: v.Checkout.Kind == repos.Worktree, Changed: v.Changed, filePattern: r.FileLink}
	res := resolver{repo: r.Name, checkout: co, pattern: r.FileLink, owners: owners, seen: func(rel string) {
		b.images[r.Name+"\x00"+co+"\x00"+rel] = image{root: v.Checkout.Path, exclude: r.Exclude}
	}}
	for _, d := range v.Docs {
		doc := &Doc{Key: docKey(d), Kind: d.Kind, Rel: d.Rel, Changed: contains(v.Changed, d.Rel)}
		if r.FileLink != "" && co == MainCheckout {
			doc.FileURL = render.FileLink(r.FileLink, d.Rel, 0)
		}
		src, err := repos.ReadFile(v.Checkout.Path, d.Rel, r.Exclude)
		if err != nil {
			doc.Problem = problem(err)
			doc.Title = title(d, nil)
			view.Docs = append(view.Docs, doc)
			continue
		}
		switch d.Kind {
		case "readme":
			view.Readme = docs.ParseReadme(src, cfg.Vocabulary)
			doc.Unreadable = view.Readme.Unreadable
		case "spec":
			view.Spec = docs.ParseSpec(src)
			doc.Unreadable = view.Spec.Unreadable
		case "uat":
			view.UAT = docs.ParseUAT(src, cfg.Vocabulary)
			doc.Unreadable = view.UAT.Unreadable
		case "roadmap":
			view.Roadmap = docs.ParseRoadmap(src, cfg.Vocabulary)
			doc.Unreadable = view.Roadmap.Unreadable
		case "adr":
			a := docs.ParseADR(d.Rel, src)
			view.ADRs = append(view.ADRs, a)
			doc.Unreadable = a.Unreadable
		}
		doc.Title = title(d, src)
		if out, err := render.Render(src, d.Rel, res); err == nil {
			doc.HTML = string(out.HTML)
		} else {
			doc.Problem = "couldn't be rendered"
		}
		view.Docs = append(view.Docs, doc)
	}
	view.Summary = summarise(view)
	return view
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
			return fmt.Sprintf("%04d", a.Number)
		}
	}
	return path.Base(d.Rel)
}

func summarise(v *View) Summary {
	s := Summary{Status: v.Readme.Status}
	s.StepsDone, s.StepsTotal = v.Roadmap.Progress()
	s.UATDone, s.UATTotal = v.UAT.Ticked()
	for _, ph := range v.Roadmap.Phases {
		left := false
		for _, st := range ph.Steps {
			if !st.Done && !st.Skipped {
				left = true
				break
			}
		}
		if left {
			s.PhaseID, s.PhaseTitle = ph.ID, ph.Title
			break
		}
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
