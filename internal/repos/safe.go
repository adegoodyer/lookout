package repos

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// MaxDoc caps a doc overwatch reads: specs and roadmaps are tens of kilobytes; one larger than this is shown by its
// size alone (UAT N.10).
const MaxDoc = 5 << 20

// neverRead is matched against every part of a path, whatever the config says: files that hold secrets in the repos
// this tool is pointed at (UAT N.5). A doc pattern can't reach them, so a careless glob can't publish one on a page.
// The token patterns are names of token files (tokens.yaml, hub-token), not every name with "token" in it - an ADR
// about session tokens is a doc.
var neverRead = []string{".env", ".env.*", "*.pem", "*.key", "*.p12", "*.pfx", "tokens*", "*.token", "*-token", "*_token",
	"*.tfstate", "*.tfstate.*", "*.ignore", "id_rsa*", "id_ed25519*", "id_ecdsa*"}

// ErrRefused means a path was asked for that overwatch must not read; the message says why, without the file's contents.
var ErrRefused = errors.New("refused")

// ErrTooLarge means the file is over MaxDoc.
var ErrTooLarge = errors.New("too large")

// Refused reports why overwatch won't read rel inside a checkout, or "" when it may: rel must stay inside, and no part
// of it may be .git or match the built-in list or the repo's exclude globs.
func Refused(rel string, exclude []string) string {
	if rel == "" || path.IsAbs(rel) || filepath.IsAbs(rel) {
		return "not a path inside the repo"
	}
	clean := path.Clean(filepath.ToSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "leaves the repo"
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".git" {
			return "inside .git"
		}
		for _, p := range neverRead {
			if ok, _ := path.Match(p, strings.ToLower(part)); ok {
				return "on the never-read list (" + p + ")"
			}
		}
	}
	for _, g := range exclude {
		if ok, _ := path.Match(g, clean); ok {
			return "excluded by the config (" + g + ")"
		}
		if ok, _ := path.Match(g, path.Base(clean)); ok {
			return "excluded by the config (" + g + ")"
		}
	}
	return ""
}

// ReadFile reads rel inside root, refusing anything Refused names and anything whose real path - symlinks followed -
// lands outside root (UAT N.4).
func ReadFile(root, rel string, exclude []string) ([]byte, error) {
	if why := Refused(rel, exclude); why != "" {
		return nil, fmt.Errorf("%s: %w: %s", rel, ErrRefused, why)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	inside, err := filepath.Rel(realRoot, real)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s: %w: a link to somewhere outside the repo", rel, ErrRefused)
	}
	// the target is checked as well as the name, so a link called roadmap.md can't open .env
	if at := filepath.ToSlash(inside); at == path.Clean(filepath.ToSlash(rel)) {
		// no link on the way: it is the name checked above
	} else if why := Refused(at, exclude); why != "" {
		return nil, fmt.Errorf("%s: %w: a link to a file that is %s", rel, ErrRefused, why)
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w: not a regular file", rel, ErrRefused)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxDoc+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxDoc {
		return nil, fmt.Errorf("%s: %w (%d bytes or more)", rel, ErrTooLarge, MaxDoc+1)
	}
	return b, nil
}
