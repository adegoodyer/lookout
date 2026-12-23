package repos

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

// openRepo opens a main checkout or a linked worktree, as go-git's PlainOpen does with EnableDotGitCommonDir, but
// with object storage that also reads the loose-*.pack files git maintenance's loose-objects task writes. go-git
// finds only pack-*.pack, so in a repo where git maintenance runs every object in those packs - recent commits
// among them - would be missing, and with them the history a merge base needs. Close it when done.
func openRepo(dir string) (*git.Repository, func(), error) {
	gitdir, common, err := gitDirs(dir)
	if err != nil {
		return nil, nil, err
	}
	var fs = osfs.New(gitdir)
	objects := filepath.Join(gitdir, "objects")
	if common != "" {
		fs = dotgit.NewRepositoryFilesystem(osfs.New(gitdir), osfs.New(common))
		objects = filepath.Join(common, "objects")
	}
	s := &storer{Storage: filesystem.NewStorage(fs, cache.NewObjectLRUDefault()), packDir: filepath.Join(objects, "pack")}
	r, err := git.Open(s, osfs.New(dir))
	if err != nil {
		s.close()
		return nil, nil, err
	}
	return r, s.close, nil
}

// gitDirs finds a checkout's git directory and, for a linked worktree, the repo's common one. A linked worktree's
// .git is a file ("gitdir: <path>"), and its git directory holds a commondir file naming the shared one.
func gitDirs(dir string) (gitdir, common string, err error) {
	dot := filepath.Join(dir, ".git")
	st, err := os.Stat(dot)
	if err != nil {
		return "", "", fmt.Errorf("not a git checkout: %w", err)
	}
	if st.IsDir() {
		return dot, "", nil
	}
	b, err := os.ReadFile(dot)
	if err != nil {
		return "", "", err
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", "", errors.New(".git is neither a directory nor a gitdir file")
	}
	gitdir = strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	if _, err := os.Stat(gitdir); err != nil {
		return "", "", fmt.Errorf("its git directory is gone (%w) - removed without git worktree remove, or mounted at another path?", err)
	}
	if c, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		common = strings.TrimSpace(string(c))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitdir, common)
		}
	}
	return gitdir, common, nil
}

// storer is go-git's filesystem storage plus the packs it doesn't look for.
type storer struct {
	*filesystem.Storage
	packDir string

	once  sync.Once
	packs []*packfile.Packfile
	files []interface{ Close() error }
}

func (s *storer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := s.Storage.EncodedObject(t, h)
	if !errors.Is(err, plumbing.ErrObjectNotFound) {
		return o, err
	}
	for _, p := range s.extraPacks() {
		if o, err := p.Get(h); err == nil {
			if t != plumbing.AnyObject && o.Type() != t {
				return nil, plumbing.ErrObjectNotFound
			}
			return o, nil
		}
	}
	return nil, err
}

func (s *storer) HasEncodedObject(h plumbing.Hash) error {
	if err := s.Storage.HasEncodedObject(h); !errors.Is(err, plumbing.ErrObjectNotFound) {
		return err
	}
	for _, p := range s.extraPacks() {
		if _, err := p.FindOffset(h); err == nil {
			return nil
		}
	}
	return plumbing.ErrObjectNotFound
}

// extraPacks opens the loose-*.pack files once, on the first object go-git couldn't find. One that won't open is
// skipped: the rest still answer.
func (s *storer) extraPacks() []*packfile.Packfile {
	s.once.Do(func() {
		names, _ := filepath.Glob(filepath.Join(s.packDir, "loose-*.pack"))
		sort.Strings(names)
		fs := osfs.New(s.packDir)
		for _, name := range names {
			base := filepath.Base(name)
			idx, err := readIndex(filepath.Join(s.packDir, strings.TrimSuffix(base, ".pack")+".idx"))
			if err != nil {
				continue
			}
			f, err := fs.Open(base)
			if err != nil {
				continue
			}
			s.files = append(s.files, f)
			s.packs = append(s.packs, packfile.NewPackfile(idx, fs, f, 0))
		}
	})
	return s.packs
}

func readIndex(path string) (*idxfile.MemoryIndex, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	idx := idxfile.NewMemoryIndex()
	if err := idxfile.NewDecoder(f).Decode(idx); err != nil {
		return nil, err
	}
	return idx, nil
}

func (s *storer) close() {
	for _, f := range s.files {
		_ = f.Close()
	}
	_ = s.Close() // the embedded filesystem.Storage, which closes go-git's own pack files
}
