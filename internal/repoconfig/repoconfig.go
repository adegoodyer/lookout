// Package repoconfig reads overwatch.yaml: the repos overwatch reads, where each project's docs are, the words they use,
// the checks and the board-sync targets. A file is checked against the JSON Schema first, then against the rules a
// schema can't express; every problem is reported with its file and line, never just the first.
package repoconfig

import (
	"fmt"
	"strings"
)

// Defaults: the App Factory's layout and words, which a config changes per repo or project.
var (
	DefaultDocs = Docs{
		Readme:  "README.md",
		Spec:    "docs/01-specification.md",
		UAT:     "docs/02-user-acceptance-tests.md",
		Roadmap: "docs/03-roadmap.md",
		ADRs:    "docs/adr/*.md",
		Runbook: "docs/05-runbook.md",
	}
	DefaultVocabulary = Vocabulary{
		Statuses:  []string{"idea", "specification", "building", "live", "retired"},
		Done:      "✅",
		Todo:      "⬜",
		Automated: "[A]",
		Yours:     "you",
	}
)

const (
	defaultBranch   = "main"
	defaultProjects = "apps/*"
)

// Config is a loaded overwatch.yaml with every default filled in.
type Config struct {
	Repos      []Repo
	Vocabulary Vocabulary
	Checks     Checks
	Targets    []Target
	Footer     string
	File       string // where it was read from
}

// Repo is one repo to read.
type Repo struct {
	Name          string
	Path          string
	DefaultBranch string
	Worktrees     string // a glob relative to Path; empty means the main checkout only
	Projects      string // a glob relative to Path, or "."
	Docs          Docs
	ExtraProjects []ExtraProject
	Exclude       []string
	FileLink      string // a URL pattern with {path} and {line}; empty means no "open on GitHub"
}

// ExtraProject is a project outside the projects glob, with its own layout.
type ExtraProject struct {
	Name string
	Dir  string
	Docs Docs
}

// Docs says where a project's docs are, relative to it. ADRs is a glob.
type Docs struct {
	Readme, Spec, UAT, Roadmap, ADRs string
	Runbook                          string // only looked for, by the docs-for-status check
}

// over returns d with every empty field taken from base.
func (d Docs) over(base Docs) Docs {
	pick := func(v, b string) string {
		if v == "" {
			return b
		}
		return v
	}
	return Docs{pick(d.Readme, base.Readme), pick(d.Spec, base.Spec), pick(d.UAT, base.UAT), pick(d.Roadmap, base.Roadmap), pick(d.ADRs, base.ADRs), pick(d.Runbook, base.Runbook)}
}

// Vocabulary is the words the docs use.
type Vocabulary struct {
	Statuses  []string
	Done      string
	Todo      string
	Automated string
	Yours     string // in bold at the start of what a step leaves to the reader
}

// Checks says which conformance checks run and how loudly.
type Checks struct {
	Disable  []string
	Severity map[string]string
}

// Target is a board-sync receiver.
type Target struct {
	Name      string
	URL       string
	TokenFile string
}

// Problem is one thing wrong with a config file, at a line where it can be found.
type Problem struct {
	File string
	Line int
	Msg  string
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", p.File, p.Line, p.Msg)
	}
	return p.File + ": " + p.Msg
}

// Problems is every problem found, sorted by line.
type Problems []Problem

func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}
