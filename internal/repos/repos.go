// Package repos finds what overwatch reads: each repo's main checkout and its linked worktrees, the projects in each and
// the docs each project has. It reads git through go-git, so the image needs no git binary, and files only through
// ReadFile, which never leaves a checkout or opens a file on the never-read list.
package repos

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// Kind tells a repo's main checkout from a linked worktree.
type Kind string

const (
	Main     Kind = "main"
	Worktree Kind = "worktree"
)

// Checkout is a repo's main checkout or one of its worktrees.
type Checkout struct {
	Repo     string
	Kind     Kind
	Name     string // the worktree's directory name (feature-search); empty for the main checkout
	Path     string
	Branch   string // empty when HEAD is detached
	Head     string // the commit, 8 characters
	HeadTime time.Time
	Subject  string    // the head commit's first line
	Active   time.Time // the last sign of work: a changed doc, the index or HEAD

	commit plumbing.Hash
}

// Label is how pages name the checkout: its worktree name, or the repo's default branch for the main checkout.
func (c Checkout) Label(defaultBranch string) string {
	if c.Kind == Main {
		return defaultBranch
	}
	return c.Name
}

// Doc is one of a project's docs.
type Doc struct {
	Kind string // readme, spec, uat, roadmap, adr
	Rel  string // relative to the checkout, with / separators

	Records string // for a specification: the glob its project's decision records match, relative to the checkout
}

// Version is a project as it is in one checkout.
type Version struct {
	Checkout *Checkout
	Dir      string // the project's directory, relative to the checkout
	Docs     []Doc
	Base     map[string][]byte // each changed doc as it was where the branch left the default branch; absent when new
	Changed  []string          // in a worktree, the docs that differ from the default branch (Rel), sorted
}

// Project is one project, with its version in each checkout that has it.
type Project struct {
	ID       string // <repo>/<name>
	Repo     string
	Name     string
	Layout   repoconfig.Docs
	Main     *Version   // nil for a draft - a project only in worktrees
	Versions []*Version // every checkout's version, the main one first
}

// Draft is a project that exists only in worktrees, such as one /new-app has just written.
func (p *Project) Draft() bool { return p.Main == nil }

// Changed are the worktree versions whose docs differ from the default branch.
func (p *Project) Changed() []*Version {
	var out []*Version
	for _, v := range p.Versions {
		if v.Checkout.Kind == Worktree && len(v.Changed) > 0 {
			out = append(out, v)
		}
	}
	return out
}

// Snapshot is everything found in one pass.
type Snapshot struct {
	Checkouts []*Checkout
	Projects  []*Project
	Warnings  []string // what couldn't be read and why - overwatch check prints them, the pages show them

	Watch []string // the directories whose files decide what a board shows

	find    *Finder
	watched map[string]bool
}

// Discover reads every configured repo. A repo or worktree that can't be read is a warning, not a failure: the rest
// still show.
func Discover(cfg *repoconfig.Config) *Snapshot { return NewFinder().Discover(cfg) }

func discover(cfg *repoconfig.Config, f *Finder) *Snapshot {
	s := &Snapshot{find: f}
	for _, r := range cfg.Repos {
		s.repo(r)
	}
	sort.SliceStable(s.Projects, func(i, j int) bool { return s.Projects[i].ID < s.Projects[j].ID })
	return s
}

// watch adds a directory to watch, once and only when it is there: its parent is watched too, so one made later is
// picked up by the pass that its making starts.
func (s *Snapshot) watch(dir string) {
	if s.watched[dir] {
		return
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	if s.watched == nil {
		s.watched = map[string]bool{}
	}
	s.watched[dir] = true
	s.Watch = append(s.Watch, dir)
}

// active moves the checkout's last sign of work forward to the newest of files.
func (c *Checkout) active(files ...string) {
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(c.Active) {
			c.Active = st.ModTime()
		}
	}
}

// warn records a warning once - every worktree has the same files, so the same reason would repeat per checkout.
func (s *Snapshot) warn(format string, args ...any) {
	w := fmt.Sprintf(format, args...)
	if !slices.Contains(s.Warnings, w) {
		s.Warnings = append(s.Warnings, w)
	}
}

func (s *Snapshot) repo(r repoconfig.Repo) {
	main, gr, closeMain, err := open(r.Name, Main, "", r.Path, nil)
	if err != nil {
		s.warn("%s: can't read the repo at its path: %v", r.Name, err)
		return
	}
	defer closeMain()
	defaultCommit := branchCommit(gr, r.DefaultBranch)
	if defaultCommit == nil {
		s.warn("%s: no branch %s, so worktree changes can't be compared with it", r.Name, r.DefaultBranch)
	}
	checkouts := []*Checkout{main}
	dirs, names := s.worktrees(r)
	for i, d := range dirs {
		if st, err := os.Stat(filepath.Join(d, ".git")); err != nil || st.IsDir() {
			continue // a linked worktree has a .git file, not a directory
		}
		// its commits are read through the main checkout's handle: worktrees share one object store, and opening
		// its packs once per worktree is most of the cost
		wt, _, closeWT, err := open(r.Name, Worktree, names[i], d, gr)
		if err != nil {
			if mountedElsewhere(r.Path, d) {
				// the repo has this worktree's git data, but the path its .git file names isn't here: the repo is
				// mounted at a different path than on the machine that made the worktree (ADR 0005)
				s.warn("%s: worktree %s can't be read - the repo is mounted at a different path here than on your machine; mount it at the same path (%s)", r.Name, filepath.Base(d), r.Path)
				continue
			}
			s.warn("%s: worktree %s can't be read: %v", r.Name, filepath.Base(d), err)
			continue
		}
		closeWT()
		checkouts = append(checkouts, wt)
	}
	// where each branch left the default branch: slow the first time, so it runs while the docs are listed and hashed.
	// Only this goroutine uses the repo's handle until based is closed
	bases, based := map[*Checkout]*object.Commit{}, make(chan struct{})
	go func() {
		defer close(based)
		for _, c := range checkouts[1:] {
			bases[c] = s.find.base(gr, c.commit, defaultCommit)
		}
	}()
	s.Checkouts = append(s.Checkouts, checkouts...)
	switch r.Worktrees {
	case repoconfig.NoWorktrees:
	case "":
		if admin := worktreeAdmin(r.Path); admin != "" {
			s.watch(filepath.Dir(admin)) // the first worktree makes the folder inside it
			s.watch(admin)
		}
	default:
		s.watch(filepath.Dir(filepath.Join(r.Path, filepath.FromSlash(r.Worktrees))))
	}
	for _, c := range checkouts {
		if gitdir, _, err := gitDirs(c.Path); err == nil {
			s.watch(gitdir) // HEAD and the index
			c.active(filepath.Join(gitdir, "HEAD"), filepath.Join(gitdir, "index"))
		}
		if r.Projects != "." {
			s.watch(filepath.Dir(filepath.Join(c.Path, filepath.FromSlash(r.Projects))))
		}
	}
	if _, common, err := gitDirs(r.Path); err == nil {
		if common == "" {
			common = filepath.Join(r.Path, ".git")
		}
		s.watch(filepath.Dir(filepath.Join(common, "refs", "heads", filepath.FromSlash(r.DefaultBranch))))
	}

	byName := map[string]*Project{}
	var linked []*Version // the worktrees' versions
	var order []string
	for _, c := range checkouts {
		for _, f := range projectDirs(r, c.Path) {
			p, ok := byName[f.name]
			if !ok {
				p = &Project{ID: r.Name + "/" + f.name, Repo: r.Name, Name: f.name, Layout: f.layout}
				byName[f.name] = p
				order = append(order, f.name)
			}
			v := &Version{Checkout: c, Dir: f.dir, Docs: s.docs(r, c, f)}
			s.watch(filepath.Join(c.Path, filepath.FromSlash(f.dir)))
			for _, l := range []string{f.layout.Readme, f.layout.Spec, f.layout.UAT, f.layout.Roadmap, f.layout.ADRs} {
				s.watch(filepath.Dir(filepath.Join(c.Path, filepath.FromSlash(path.Join(f.dir, l)))))
			}
			if c.Kind == Main {
				p.Main = v
			} else {
				linked = append(linked, v)
			}
			p.Versions = append(p.Versions, v)
		}
	}
	hashes := s.find.hashAll(r, linked)
	<-based
	for _, v := range linked {
		v.Changed, v.Base = s.find.changed(gr, v, hashes[v], bases[v.Checkout])
	}
	for _, n := range order {
		s.Projects = append(s.Projects, byName[n])
	}
}

// worktrees lists where a repo's linked worktrees are and what to call each: the config's glob, or git's own list of them
// without one.
func (s *Snapshot) worktrees(r repoconfig.Repo) (dirs, names []string) {
	if r.Worktrees == repoconfig.NoWorktrees {
		return nil, nil
	}
	if r.Worktrees != "" {
		dirs, _ = filepath.Glob(filepath.Join(r.Path, filepath.FromSlash(r.Worktrees)))
		sort.Strings(dirs)
		for _, d := range dirs {
			names = append(names, filepath.Base(d))
		}
		return dirs, names
	}
	admin := worktreeAdmin(r.Path)
	entries, err := os.ReadDir(admin)
	if admin == "" || err != nil {
		return nil, nil
	}
	taken := map[string]bool{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(admin, e.Name(), "gitdir"))
		if err != nil {
			continue
		}
		dir := strings.TrimSpace(string(b)) // where its .git file is
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(admin, e.Name(), dir)
		}
		dir = filepath.Dir(dir)
		if dir == filepath.Clean(r.Path) {
			continue // the config's path is itself a worktree
		}
		if _, err := os.Stat(dir); err != nil {
			if inside, err := filepath.Rel(r.Path, dir); err != nil || strings.HasPrefix(inside, "..") {
				// under the repo it is a deleted worktree git still lists; elsewhere it may only not be mounted
				s.warn("%s: worktree %s isn't here - its folder is %s. Mount it at the same path, or run git worktree prune if it is gone", r.Name, e.Name(), dir)
			}
			continue
		}
		// a folder names it, as with a glob; two folders of one name need git's own, which is unique
		name := filepath.Base(dir)
		if taken[name] {
			name = e.Name()
		}
		taken[name] = true
		dirs, names = append(dirs, dir), append(names, name)
	}
	return dirs, names
}

// worktreeAdmin is the folder in which git keeps what it knows of a repo's linked worktrees; "" when dir isn't a repo.
func worktreeAdmin(dir string) string {
	gitdir, common, err := gitDirs(dir)
	if err != nil {
		return ""
	}
	if common != "" {
		gitdir = common
	}
	return filepath.Join(gitdir, "worktrees")
}

// mountedElsewhere reports whether a worktree's .git file names a git directory that isn't here while the repo holds
// that worktree's data under .git/worktrees - the sign of a repo mounted at a different path.
func mountedElsewhere(repo, worktree string) bool {
	if _, _, err := gitDirs(worktree); err == nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(worktree, ".git"))
	if err != nil {
		return false
	}
	named := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "gitdir:"))
	if _, err := os.Stat(named); err == nil {
		return false
	}
	_, err = os.Stat(filepath.Join(repo, ".git", "worktrees", filepath.Base(named)))
	return err == nil
}

type projectDir struct {
	name, dir string // dir relative to the checkout
	layout    repoconfig.Docs
}

// projectDirs lists the projects in one checkout: the projects glob's directories, then the extra projects that exist.
func projectDirs(r repoconfig.Repo, root string) []projectDir {
	var out []projectDir
	if r.Projects == "." {
		out = append(out, projectDir{name: r.Name, dir: ".", layout: r.Docs})
	} else {
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(r.Projects)))
		sort.Strings(matches)
		for _, m := range matches {
			st, err := os.Stat(m)
			if err != nil || !st.IsDir() || strings.HasPrefix(filepath.Base(m), ".") || strings.HasPrefix(filepath.Base(m), "_") {
				continue // _shared, .github and the like hold no project
			}
			rel, _ := filepath.Rel(root, m)
			out = append(out, projectDir{name: filepath.Base(m), dir: filepath.ToSlash(rel), layout: r.Docs})
		}
	}
	for _, e := range r.ExtraProjects {
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(e.Dir))); err == nil && st.IsDir() {
			out = append(out, projectDir{name: e.Name, dir: e.Dir, layout: e.Docs})
		}
	}
	return out
}

// docs lists a project's docs that exist in a checkout, skipping - with a warning - any the never-read rules refuse.
func (s *Snapshot) docs(r repoconfig.Repo, c *Checkout, f projectDir) []Doc {
	var out []Doc
	add := func(kind, rel string) {
		rel = path.Clean(path.Join(f.dir, rel))
		if why := s.find.refused(r.Name, rel, r.Exclude); why != "" {
			s.warn("%s: %s isn't read - %s", r.Name, rel, why)
			return
		}
		if st, err := os.Stat(filepath.Join(c.Path, filepath.FromSlash(rel))); err == nil && st.Mode().IsRegular() {
			d := Doc{Kind: kind, Rel: rel}
			if kind == "spec" {
				d.Records = path.Clean(path.Join(f.dir, f.layout.ADRs))
			}
			out = append(out, d)
		}
	}
	add("readme", f.layout.Readme)
	add("spec", f.layout.Spec)
	add("uat", f.layout.UAT)
	add("roadmap", f.layout.Roadmap)
	matches, _ := filepath.Glob(filepath.Join(c.Path, filepath.FromSlash(path.Join(f.dir, f.layout.ADRs))))
	sort.Strings(matches)
	projectRoot := filepath.Join(c.Path, filepath.FromSlash(f.dir))
	for _, m := range matches {
		rel, _ := filepath.Rel(projectRoot, m) // add joins the project's directory itself
		add("adr", filepath.ToSlash(rel))
	}
	return out
}

// open reads a checkout's branch and head through go-git. A linked worktree finds its repo through its .git file.
// The caller closes it once done with the repository. objects reads its commits, or its own store when nil.
func open(repo string, kind Kind, name, dir string, objects *git.Repository) (*Checkout, *git.Repository, func(), error) {
	gr, closeRepo, err := openRepo(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	c := &Checkout{Repo: repo, Kind: kind, Name: name, Path: dir}
	head, err := gr.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return c, gr, closeRepo, nil // a repo with no commits yet
		}
		closeRepo()
		return nil, nil, nil, err
	}
	if head.Name().IsBranch() {
		c.Branch = head.Name().Short()
	}
	c.Head = head.Hash().String()[:8]
	c.commit = head.Hash()
	if objects == nil {
		objects = gr
	}
	if commit, err := objects.CommitObject(head.Hash()); err == nil {
		c.HeadTime = commit.Committer.When
		c.Subject, _, _ = strings.Cut(commit.Message, "\n")
	}
	return c, gr, closeRepo, nil
}

// branchCommit is a branch's commit, read from the repo's shared object store; nil when there is none.
func branchCommit(gr *git.Repository, branch string) *object.Commit {
	ref, err := gr.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return nil
	}
	commit, err := gr.CommitObject(ref.Hash())
	if err != nil {
		return nil
	}
	return commit
}
