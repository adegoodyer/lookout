package repos

import (
	"container/heap"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// Finder discovers what overwatch reads and remembers what can't have changed between passes: merge bases and the blobs
// in them (commits never change) and the hash of each file whose size and modified time are the same. Every worktree
// holds a copy of every doc, so without this each pass would read and hash thousands of unchanged files.
type Finder struct {
	mu    sync.Mutex // one pass at a time
	fmu   sync.Mutex // files and seen, as a pass hashes many docs at once
	bases map[[2]plumbing.Hash]plumbing.Hash
	blobs map[baseDoc]plumbing.Hash // zero: the base doesn't have the doc
	files map[string]fileHash
	texts map[plumbing.Hash][]byte // the base versions of changed docs, by blob
	why   map[string]string        // Refused, by repo and path - the same docs are asked about in every worktree
	seen  map[string]bool          // the files of this pass, so removed ones are forgotten
}

type baseDoc struct {
	base plumbing.Hash
	rel  string
}

type fileHash struct {
	size int64
	mod  time.Time
	hash plumbing.Hash
}

// NewFinder returns a Finder that remembers nothing yet.
func NewFinder() *Finder {
	return &Finder{bases: map[[2]plumbing.Hash]plumbing.Hash{}, blobs: map[baseDoc]plumbing.Hash{}, files: map[string]fileHash{}, why: map[string]string{}, texts: map[plumbing.Hash][]byte{}}
}

func (f *Finder) refused(repo, rel string, exclude []string) string {
	k := repo + "\x00" + rel
	w, ok := f.why[k]
	if !ok {
		w = Refused(rel, exclude)
		f.why[k] = w
	}
	return w
}

// racy is how recently a file may have been written for its modified time not to be trusted: another write in the
// same clock tick would leave size and time as they were.
const racy = 2 * time.Second

// hash is a doc's blob hash, from memory when the file hasn't changed. ok is false when it can't be read.
func (f *Finder) hash(root, rel string, exclude []string) (plumbing.Hash, bool) {
	p := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Lstat(p)
	f.fmu.Lock()
	f.seen[p] = true
	old, ok := f.files[p]
	f.fmu.Unlock()
	if err != nil {
		return plumbing.ZeroHash, false
	}
	plain := st.Mode().IsRegular() // a link's own size and time say nothing about its target
	if ok && plain && old.size == st.Size() && old.mod.Equal(st.ModTime()) {
		return old.hash, true
	}
	b, err := ReadFile(root, rel, exclude)
	if err != nil {
		f.fmu.Lock()
		delete(f.files, p)
		f.fmu.Unlock()
		return plumbing.ZeroHash, false
	}
	h := plumbing.ComputeHash(plumbing.BlobObject, b)
	if plain && time.Since(st.ModTime()) > racy {
		f.fmu.Lock()
		f.files[p] = fileHash{size: st.Size(), mod: st.ModTime(), hash: h}
		f.fmu.Unlock()
	}
	return h, true
}

// baseBlob is a doc's hash in a merge base, looked up in its tree once.
func (f *Finder) baseBlob(base plumbing.Hash, tree func() *object.Tree, rel string) plumbing.Hash {
	k := baseDoc{base, rel}
	if h, ok := f.blobs[k]; ok {
		return h
	}
	t := tree()
	if t == nil {
		return plumbing.ZeroHash
	}
	h := plumbing.ZeroHash
	if e, err := t.FindEntry(rel); err == nil {
		h = e.Hash
	}
	f.blobs[k] = h
	return h
}

// Discover reads every configured repo. A repo or worktree that can't be read is a warning, not a failure: the rest
// still show.
func (f *Finder) Discover(cfg *repoconfig.Config) *Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = map[string]bool{}
	s := discover(cfg, f)
	for p := range f.files {
		if !f.seen[p] {
			delete(f.files, p)
		}
	}
	return s
}

// base is where a worktree's branch left the default branch - their merge base, worked out once per pair of commits.
// With no common commit it is the default branch itself; nil when there's nothing to compare with.
func (f *Finder) base(gr *git.Repository, head plumbing.Hash, defaultCommit *object.Commit) *object.Commit {
	if defaultCommit == nil {
		return nil
	}
	k := [2]plumbing.Hash{head, defaultCommit.Hash}
	if h, ok := f.bases[k]; ok {
		if c, err := gr.CommitObject(h); err == nil {
			return c
		}
	}
	base := defaultCommit
	if hc, err := gr.CommitObject(head); err == nil {
		if mb := mergeBase(hc, defaultCommit); mb != nil {
			base = mb
		}
	}
	f.bases[k] = base.Hash
	return base
}

// hashAll hashes every worktree's docs, several at once: a first pass reads thousands of files.
func (f *Finder) hashAll(r repoconfig.Repo, versions []*Version) map[*Version][]docHash {
	out := make(map[*Version][]docHash, len(versions))
	for _, v := range versions {
		out[v] = make([]docHash, len(v.Docs))
	}
	var jobs []func()
	for _, v := range versions {
		for i, d := range v.Docs {
			at := &out[v][i]
			jobs = append(jobs, func() { at.hash, at.ok = f.hash(v.Checkout.Path, d.Rel, r.Exclude) })
		}
	}
	Each(jobs)
	return out
}

// docHash is a doc's hash; ok is false when it can't be read.
type docHash struct {
	hash plumbing.Hash
	ok   bool
}

// Each runs jobs on every core and returns when all are done.
func Each(jobs []func()) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(jobs)) {
		wg.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(jobs)); i = next.Add(1) - 1 {
				jobs[i]()
			}
		})
	}
	wg.Wait()
}

// changed lists a worktree version's docs that differ from where its branch left the default branch (the merge
// base), committed or not. Measured from there, a doc the default branch has changed since doesn't count as the
// worktree's.
func (f *Finder) changed(gr *git.Repository, v *Version, mine []docHash, base *object.Commit) ([]string, map[string][]byte) {
	if base == nil {
		return nil, nil
	}
	var tree *object.Tree
	getTree := func() *object.Tree {
		if tree == nil {
			tree, _ = base.Tree()
		}
		return tree
	}
	var out []string
	texts := map[string][]byte{}
	for i, d := range v.Docs {
		if !mine[i].ok {
			continue
		}
		was := f.baseBlob(base.Hash, getTree, d.Rel)
		if was == mine[i].hash {
			continue
		}
		out = append(out, d.Rel) // new on the branch, or different
		v.Checkout.active(filepath.Join(v.Checkout.Path, filepath.FromSlash(d.Rel)))
		if b, ok := f.text(gr, was); ok {
			texts[d.Rel] = b
		}
	}
	sort.Strings(out)
	return out, texts
}

// text is a blob's contents, up to MaxDoc.
func (f *Finder) text(gr *git.Repository, h plumbing.Hash) ([]byte, bool) {
	if h.IsZero() {
		return nil, false
	}
	if b, ok := f.texts[h]; ok {
		return b, true
	}
	blob, err := gr.BlobObject(h)
	if err != nil || blob.Size > MaxDoc {
		return nil, false
	}
	rd, err := blob.Reader()
	if err != nil {
		return nil, false
	}
	defer func() { _ = rd.Close() }()
	b, err := io.ReadAll(rd)
	if err != nil {
		return nil, false
	}
	f.texts[h] = b
	return b, true
}

const (
	fromA = 1 << iota
	fromB
	stale // an ancestor of a common commit: it can't be a better base
)

// mergeBase is where two commits' histories meet, found as git does: walk back from both, newest first, and stop once
// everything left to visit is behind a common commit. go-git's own MergeBase reads a whole history first, which takes
// seconds per worktree in a repo with thousands of commits. nil when they share none.
func mergeBase(a, b *object.Commit) *object.Commit {
	if a.Hash == b.Hash {
		return a
	}
	flags := map[plumbing.Hash]int{a.Hash: fromA, b.Hash: fromB}
	q := &commits{a, b}
	heap.Init(q)
	var found []*object.Commit
	// go on while a commit is left that could be common, or - as commits made in the same second come in any order -
	// one new enough to show that a common commit already found is behind another
	live := func() bool {
		for _, c := range *q {
			if flags[c.Hash]&stale == 0 {
				return true
			}
			for _, f := range found {
				if !c.Committer.When.Before(f.Committer.When) {
					return true
				}
			}
		}
		return false
	}
	for q.Len() > 0 && live() {
		c := heap.Pop(q).(*object.Commit)
		fl := flags[c.Hash]
		if fl&(fromA|fromB) == fromA|fromB && fl&stale == 0 {
			found = append(found, c)
			fl |= stale // for its parents; c itself stays a candidate
		}
		for i := range c.ParentHashes {
			ph := c.ParentHashes[i]
			if flags[ph]&fl == fl {
				continue
			}
			p, err := c.Parent(i)
			if err != nil {
				continue // a shallow clone ends here
			}
			flags[ph] |= fl
			heap.Push(q, p)
		}
	}
	for _, c := range found {
		if flags[c.Hash]&stale == 0 {
			return c
		}
	}
	return nil
}

// commits is a queue of commits, newest first.
type commits []*object.Commit

func (c commits) Len() int           { return len(c) }
func (c commits) Less(i, j int) bool { return c[i].Committer.When.After(c[j].Committer.When) }
func (c commits) Swap(i, j int)      { c[i], c[j] = c[j], c[i] }
func (c *commits) Push(x any)        { *c = append(*c, x.(*object.Commit)) }
func (c *commits) Pop() any {
	old := *c
	x := old[len(old)-1]
	*c = old[:len(old)-1]
	return x
}
