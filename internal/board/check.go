package board

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/adegoodyer/overwatch/internal/checks"
	"github.com/adegoodyer/overwatch/internal/docs"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/repos"
)

// check runs the conformance checks on every version of every project. It comes after all of them are read, because a
// step can need another project's.
func (bl *Builder) check(b *Board, snap *repos.Snapshot) {
	byRepo := map[string]repoconfig.Repo{}
	for _, r := range bl.cfg.Repos {
		byRepo[r.Name] = r
	}
	steps := map[string]map[string]bool{}
	for _, p := range b.Projects {
		ids := map[string]bool{}
		for _, ph := range p.Default().Roadmap.Phases {
			for _, s := range ph.Steps {
				ids[s.ID] = true
			}
		}
		steps[p.ID] = ids
	}
	var jobs []func()
	trees := map[string]*tree{}
	for _, sp := range snap.Projects {
		p := b.Project(sp.Repo, sp.Name)
		if p == nil {
			continue
		}
		for _, sv := range sp.Versions {
			v := p.Main
			if sv.Checkout.Kind == repos.Worktree {
				v = p.Version(sv.Checkout.Name)
			}
			if v == nil {
				continue
			}
			t := trees[sv.Checkout.Path]
			if t == nil {
				t = &tree{root: sv.Checkout.Path, exclude: byRepo[sp.Repo].Exclude, seen: map[string]found{}, anchors: &bl.anchors}
				trees[sv.Checkout.Path] = t
			}
			in := checks.Project{Dir: sv.Dir, Layout: sp.Layout, Readme: v.Readme, Spec: v.Spec, UAT: v.UAT, Roadmap: v.Roadmap, Target: t.target,
				Step: func(repo, project, id string) bool { return steps[repo+"/"+project][id] }}
			for _, d := range v.Docs {
				in.Docs = append(in.Docs, checks.Doc{Key: d.Key, Kind: d.Kind, Title: d.Title, Rel: d.Rel, Unreadable: d.Unreadable, Links: d.links, ADR: d.ADR})
			}
			jobs = append(jobs, func() {
				v.Findings = checks.Run(in, bl.cfg.Vocabulary, bl.cfg.Checks)
				for _, f := range v.Findings {
					if f.Severity == checks.Warning {
						v.Summary.Warnings++
					} else {
						v.Summary.Infos++
					}
				}
			})
		}
	}
	repos.Each(jobs)
}

// tree answers what a link points at in one checkout, asking the disk once for each path in a build.
type tree struct {
	root    string
	exclude []string
	anchors *anchorCache

	mu   sync.Mutex
	seen map[string]found
}

type found struct {
	there   bool
	anchors map[string]bool
}

func (t *tree) target(rel string) (bool, map[string]bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.seen[rel]
	if !ok {
		f = t.look(rel)
		t.seen[rel] = f
	}
	return f.there, f.anchors
}

func (t *tree) look(rel string) found {
	full := filepath.Join(t.root, filepath.FromSlash(rel))
	st, err := os.Stat(full)
	if err != nil {
		return found{there: t.unfilled(rel)}
	}
	if st.IsDir() || !strings.HasSuffix(strings.ToLower(rel), ".md") {
		return found{there: true}
	}
	return found{there: true, anchors: t.anchors.of(full, st, func() ([]byte, error) { return repos.ReadFile(t.root, rel, t.exclude) })}
}

// unfilled is whether a missing path is in an empty folder. That is what a submodule looks like until it is filled in,
// which worktrees usually don't do, so the link may well be right.
func (t *tree) unfilled(rel string) bool {
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if in, err := os.ReadDir(filepath.Join(t.root, filepath.FromSlash(dir))); err == nil {
			return len(in) == 0
		}
	}
	return false
}

// anchorCache keeps each linked file's anchors from build to build, until the file changes.
type anchorCache struct {
	mu   sync.Mutex
	kept map[string]keptAnchors
}

type keptAnchors struct {
	at      time.Time
	size    int64
	anchors map[string]bool
}

// of is a file's anchors, or nil when overwatch won't read it, which leaves the link's heading unchecked.
func (c *anchorCache) of(full string, st os.FileInfo, read func() ([]byte, error)) map[string]bool {
	c.mu.Lock()
	k, ok := c.kept[full]
	c.mu.Unlock()
	if ok && k.at.Equal(st.ModTime()) && k.size == st.Size() {
		return k.anchors
	}
	src, err := read()
	if err != nil {
		return nil
	}
	k = keptAnchors{at: st.ModTime(), size: st.Size(), anchors: docs.Anchors(src)}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept = map[string]keptAnchors{}
	}
	c.kept[full] = k
	return k.anchors
}

// FindingGroup is one rule's findings.
type FindingGroup struct {
	Rule, Title, Severity string
	Findings              []checks.Finding
}

// FindingGroups is the findings by rule, warnings first.
func (v *View) FindingGroups() []FindingGroup {
	titles := map[string]string{}
	for _, r := range checks.Rules {
		titles[r.Name] = r.Title
	}
	var out []FindingGroup
	for _, f := range v.Findings {
		if n := len(out); n == 0 || out[n-1].Rule != f.Rule {
			out = append(out, FindingGroup{Rule: f.Rule, Title: titles[f.Rule], Severity: f.Severity})
		}
		out[len(out)-1].Findings = append(out[len(out)-1].Findings, f)
	}
	return out
}

// Heading is the anchor of the heading a line of a doc is under; "" when it is above them all.
func (d *Doc) Heading(line int) string {
	a := ""
	for _, h := range d.Headings {
		if h.Line > line {
			break
		}
		a = h.Anchor
	}
	return a
}
