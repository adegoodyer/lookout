// Package repos finds what lookout reads: each repo's main checkout and its linked worktrees, the projects in each and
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

	"github.com/adegoodyer/lookout/internal/repoconfig"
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
}

// Version is a project as it is in one checkout.
type Version struct {
	Checkout *Checkout
	Dir      string // the project's directory, relative to the checkout
	Docs     []Doc
	Changed  []string // in a worktree, the docs that differ from the default branch (Rel), sorted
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
	Warnings  []string // what couldn't be read and why - lookout check prints them, the pages show them
}

// Discover reads every configured repo. A repo or worktree that can't be read is a warning, not a failure: the rest
// still show.
func Discover(cfg *repoconfig.Config) *Snapshot {
	s := &Snapshot{}
	for _, r := range cfg.Repos {
		s.repo(r)
	}
	sort.SliceStable(s.Projects, func(i, j int) bool { return s.Projects[i].ID < s.Projects[j].ID })
	return s
}

// warn records a warning once - every worktree has the same files, so the same reason would repeat per checkout.
func (s *Snapshot) warn(format string, args ...any) {
	w := fmt.Sprintf(format, args...)
	if !slices.Contains(s.Warnings, w) {
		s.Warnings = append(s.Warnings, w)
	}
}

func (s *Snapshot) repo(r repoconfig.Repo) {
	main, gr, closeMain, err := open(r.Name, Main, "", r.Path)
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
	bases := map[*Checkout]*object.Tree{}
	if r.Worktrees != "" {
		dirs, _ := filepath.Glob(filepath.Join(r.Path, filepath.FromSlash(r.Worktrees)))
		sort.Strings(dirs)
		for _, d := range dirs {
			if st, err := os.Stat(filepath.Join(d, ".git")); err != nil || st.IsDir() {
				continue // a linked worktree has a .git file, not a directory
			}
			wt, wgr, closeWT, err := open(r.Name, Worktree, filepath.Base(d), d)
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
			// open until this repo is done: the base tree loads its subtrees lazily, through this handle
			defer closeWT()
			checkouts = append(checkouts, wt)
			bases[wt] = baseTree(wgr, defaultCommit)
		}
	}
	s.Checkouts = append(s.Checkouts, checkouts...)

	byName := map[string]*Project{}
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
			if c.Kind == Main {
				p.Main = v
			} else {
				v.Changed = changed(r, c, v, bases[c])
			}
			p.Versions = append(p.Versions, v)
		}
	}
	for _, n := range order {
		s.Projects = append(s.Projects, byName[n])
	}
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
		if why := Refused(rel, r.Exclude); why != "" {
			s.warn("%s: %s isn't read - %s", r.Name, rel, why)
			return
		}
		if st, err := os.Stat(filepath.Join(c.Path, filepath.FromSlash(rel))); err == nil && st.Mode().IsRegular() {
			out = append(out, Doc{Kind: kind, Rel: rel})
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

// changed lists a worktree version's docs that differ from where its branch left the default branch (the merge
// base), committed or not. Measured from there, a doc the default branch has changed since doesn't count as the
// worktree's. Blob hashes are compared, so nothing is decompressed.
func changed(r repoconfig.Repo, c *Checkout, v *Version, base *object.Tree) []string {
	if base == nil {
		return nil
	}
	var out []string
	for _, d := range v.Docs {
		mine, err := ReadFile(c.Path, d.Rel, r.Exclude)
		if err != nil {
			continue
		}
		entry, err := base.FindEntry(d.Rel)
		if err != nil || entry.Hash != plumbing.ComputeHash(plumbing.BlobObject, mine) {
			out = append(out, d.Rel) // new on the branch, or different
		}
	}
	sort.Strings(out)
	return out
}

// open reads a checkout's branch and head through go-git. A linked worktree finds its repo through its .git file.
// The caller closes it once done with the repository.
func open(repo string, kind Kind, name, dir string) (*Checkout, *git.Repository, func(), error) {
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
	if commit, err := gr.CommitObject(head.Hash()); err == nil {
		c.HeadTime = commit.Committer.When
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

// baseTree is the tree a worktree's branch started from on the default branch - their merge base. With no common
// commit it falls back to the default branch itself; nil when there's nothing to compare with.
func baseTree(wgr *git.Repository, defaultCommit *object.Commit) *object.Tree {
	if defaultCommit == nil {
		return nil
	}
	base := defaultCommit
	if head, err := wgr.Head(); err == nil {
		if hc, err := wgr.CommitObject(head.Hash()); err == nil {
			if mb, err := hc.MergeBase(defaultCommit); err == nil && len(mb) > 0 {
				base = mb[0]
			}
		}
	}
	tree, err := base.Tree()
	if err != nil {
		return nil
	}
	return tree
}
