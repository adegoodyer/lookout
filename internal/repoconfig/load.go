package repoconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"

	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/schema"
)

// maxFile caps the config file - a config is a few kilobytes; anything near this is a mistake.
const maxFile = 1 << 20

// Load reads the config at file. It returns the config only when there are no problems; otherwise every problem
// found, sorted by line.
func Load(file string) (*Config, Problems) {
	l := &loader{file: file}
	c := l.load()
	if len(l.problems) > 0 {
		sort.SliceStable(l.problems, func(i, j int) bool { return l.problems[i].Line < l.problems[j].Line })
		return nil, l.problems
	}
	return c, nil
}

type loader struct {
	file     string
	problems Problems
}

func (l *loader) add(line int, format string, args ...any) {
	l.problems = append(l.problems, Problem{File: l.file, Line: line, Msg: fmt.Sprintf(format, args...)})
}

// the file as written: the schema has checked its shape, so decoding can only fail on a type it didn't catch
type rawFile struct {
	Repos      []rawRepo `yaml:"repos"`
	Vocabulary struct {
		Statuses  []string `yaml:"statuses"`
		Done      string   `yaml:"done"`
		Todo      string   `yaml:"todo"`
		Automated string   `yaml:"automated"`
		Yours     string   `yaml:"yours"`
		Stages    struct {
			Specification string `yaml:"specification"`
			Building      string `yaml:"building"`
			Live          string `yaml:"live"`
			Retired       string `yaml:"retired"`
		} `yaml:"stages"`
		Columns  Columns  `yaml:"columns"`
		Headings Headings `yaml:"headings"`
	} `yaml:"vocabulary"`
	Checks struct {
		Disable  []string          `yaml:"disable"`
		Severity map[string]string `yaml:"severity"`
	} `yaml:"checks"`
	Sync struct {
		Targets []struct {
			Name      string `yaml:"name"`
			URL       string `yaml:"url"`
			TokenFile string `yaml:"token_file"`
		} `yaml:"targets"`
	} `yaml:"sync"`
	Footer string `yaml:"footer"`
}

type rawRepo struct {
	Name          string  `yaml:"name"`
	Path          string  `yaml:"path"`
	DefaultBranch string  `yaml:"default_branch"`
	Worktrees     string  `yaml:"worktrees"`
	Projects      string  `yaml:"projects"`
	Docs          rawDocs `yaml:"docs"`
	ExtraProjects []struct {
		Name string  `yaml:"name"`
		Dir  string  `yaml:"dir"`
		Docs rawDocs `yaml:"docs"`
	} `yaml:"extra_projects"`
	Exclude []string `yaml:"exclude"`
	Links   struct {
		File  string `yaml:"file"`
		Label string `yaml:"label"`
	} `yaml:"links"`
}

type rawDocs struct {
	Readme  string `yaml:"readme"`
	Spec    string `yaml:"spec"`
	UAT     string `yaml:"uat"`
	Roadmap string `yaml:"roadmap"`
	ADRs    string `yaml:"adrs"`
	Runbook string `yaml:"runbook"`
}

func (d rawDocs) docs() Docs { return Docs(d) }

func (l *loader) load() *Config {
	root, raw := l.read()
	if root == nil {
		return nil
	}
	c := &Config{File: l.file, Footer: raw.Footer, Vocabulary: DefaultVocabulary,
		Checks: Checks{Disable: raw.Checks.Disable, Severity: raw.Checks.Severity}}
	v := raw.Vocabulary
	if len(v.Statuses) > 0 {
		c.Vocabulary.Statuses = v.Statuses
	}
	for _, s := range []struct {
		to *string
		v  string
	}{{&c.Vocabulary.Done, v.Done}, {&c.Vocabulary.Todo, v.Todo}, {&c.Vocabulary.Automated, v.Automated}, {&c.Vocabulary.Yours, v.Yours}} {
		if s.v != "" {
			*s.to = s.v
		}
	}
	if c.Vocabulary.Done == c.Vocabulary.Todo {
		l.add(lineOf(root, "vocabulary"), "vocabulary: done and todo are the same mark, so ticked and unticked couldn't be told apart")
	}

	l.words(root, &c.Vocabulary, raw)

	names := map[string]int{}
	for i, r := range raw.Repos {
		at := func(keys ...string) int { return lineOf(root, append([]string{"repos", strconv.Itoa(i)}, keys...)...) }
		if first, dup := names[r.Name]; dup && r.Name != "" {
			l.add(at("name"), "repos: two repos are called %s (the first at line %d) - names make URLs and must be unique", r.Name, first)
		}
		names[r.Name] = at("name")
		repo := Repo{Name: r.Name, Path: path.Clean(r.Path), DefaultBranch: r.DefaultBranch, Worktrees: r.Worktrees,
			Projects: r.Projects, Docs: r.Docs.docs().over(DefaultDocs), Exclude: r.Exclude, FileLink: r.Links.File, LinkLabel: r.Links.Label}
		if repo.DefaultBranch == "" {
			repo.DefaultBranch = defaultBranch
		}
		if repo.Projects == "" {
			repo.Projects = defaultProjects
		}
		for _, g := range []struct{ key, glob string }{{"worktrees", r.Worktrees}, {"projects", r.Projects}} {
			if g.glob == "" {
				continue
			}
			if _, err := path.Match(g.glob, ""); err != nil {
				l.add(at(g.key), "repos.%d.%s: %q isn't a valid glob", i, g.key, g.glob)
			}
			if escapes(g.glob) {
				l.add(at(g.key), "repos.%d.%s: %q leaves the repo - globs are relative to its path", i, g.key, g.glob)
			}
		}
		extra := map[string]bool{}
		for j, e := range r.ExtraProjects {
			if extra[e.Name] {
				l.add(at("extra_projects", strconv.Itoa(j), "name"), "repos.%d.extra_projects: two are called %s", i, e.Name)
			}
			extra[e.Name] = true
			if escapes(e.Dir) {
				l.add(at("extra_projects", strconv.Itoa(j), "dir"), "repos.%d.extra_projects.%d.dir: %q leaves the repo", i, j, e.Dir)
			}
			repo.ExtraProjects = append(repo.ExtraProjects, ExtraProject{Name: e.Name, Dir: path.Clean(e.Dir), Docs: e.Docs.docs().over(repo.Docs)})
		}
		c.Repos = append(c.Repos, repo)
	}

	targets := map[string]bool{}
	for i, t := range raw.Sync.Targets {
		at := func(key string) int { return lineOf(root, "sync", "targets", strconv.Itoa(i), key) }
		if targets[t.Name] {
			l.add(at("name"), "sync.targets: two are called %s", t.Name)
		}
		targets[t.Name] = true
		if msg := plainHTTPOffMachine(t.URL); msg != "" {
			l.add(at("url"), "sync.targets.%d.url: %s", i, msg)
		}
		c.Targets = append(c.Targets, Target{Name: t.Name, URL: t.URL, TokenFile: t.TokenFile})
	}
	return c
}

// words fills in what the statuses mean and the extra names for columns and headings.
func (l *loader) words(root *yaml.Node, v *Vocabulary, raw *rawFile) {
	st := raw.Vocabulary.Stages
	for _, s := range []struct {
		to          *string
		stage, says string
	}{{&v.Stages.Specification, "specification", st.Specification}, {&v.Stages.Building, "building", st.Building},
		{&v.Stages.Live, "live", st.Live}, {&v.Stages.Retired, "retired", st.Retired}} {
		if s.says != "" {
			*s.to = s.says
			if !slices.Contains(v.Statuses, s.says) {
				l.add(lineOf(root, "vocabulary", "stages", s.stage), "vocabulary.stages.%s: %q isn't one of the statuses (%s)", s.stage, s.says, strings.Join(v.Statuses, ", "))
			}
		} else if !slices.Contains(v.Statuses, *s.to) {
			*s.to = "" // statuses of their own, none of them called this
		}
	}
	v.Columns, v.Headings = raw.Vocabulary.Columns, raw.Vocabulary.Headings
	for _, names := range [][]string{v.Columns.ID, v.Columns.Done, v.Columns.Step, v.Columns.Criterion, v.Columns.UAT, v.Columns.Needs,
		v.Columns.Topic, v.Columns.Decision, v.Columns.Why, v.Columns.Question, v.Headings.Questions} {
		for i, n := range names {
			names[i] = strings.Join(strings.Fields(strings.ToLower(n)), " ")
		}
	}
}

// escapes reports whether a relative path or glob climbs out of the directory it is relative to.
func escapes(p string) bool {
	return path.IsAbs(p) || p == ".." || strings.HasPrefix(path.Clean(p), "../")
}

// plainHTTPOffMachine explains why a sync URL is refused: the token it carries would cross the network in the clear
// (UAT N.16). Plain http is allowed only to this machine.
func plainHTTPOffMachine(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Sprintf("%q isn't a URL", raw)
	}
	if u.Scheme == "https" || hosts.IsLoopback(u.Hostname()) {
		return ""
	}
	return "plain http to " + u.Hostname() + " would send the token across the network unencrypted - use https"
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

// read parses the file and checks it against the schema. A nil node means it couldn't be used; the problems say why.
func (l *loader) read() (*yaml.Node, *rawFile) {
	f, err := os.Open(l.file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			l.add(0, "no such file")
		} else {
			l.add(0, "can't read it: %v", err)
		}
		return nil, nil
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		l.add(0, "can't read it: %v", err)
		return nil, nil
	}
	if len(b) > maxFile {
		l.add(0, "larger than %d bytes", maxFile)
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		line := 0
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		l.add(line, "not valid YAML: %s", strings.TrimPrefix(yamlLine.ReplaceAllString(err.Error(), ""), "yaml: "))
		return nil, nil
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind == 0 { // an empty file
		root = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Line: 1}
	}
	if !l.validate(root) {
		return nil, nil
	}
	var raw rawFile
	if err := root.Decode(&raw); err != nil {
		l.add(0, "%v", err)
		return nil, nil
	}
	return root, &raw
}

var (
	compileOnce sync.Once
	compiledS   *jsonschema.Schema
	compileErr  error
)

func compiled() (*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.JSON))
		if err != nil {
			compileErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if compileErr = c.AddResource(schema.URL, doc); compileErr != nil {
			return
		}
		compiledS, compileErr = c.Compile(schema.URL)
	})
	return compiledS, compileErr
}

var (
	printer   = message.NewPrinter(language.English)
	gotWant   = regexp.MustCompile(`^got (\S+), want (.+)$`)
	extraProp = regexp.MustCompile(`^additional properties '([^']+)'`)
)

// validate checks the parsed file against the schema, reporting each error at the line of the value it is about.
func (l *loader) validate(root *yaml.Node) bool {
	s, err := compiled()
	if err != nil {
		l.add(0, "the built-in schema doesn't compile: %v", err)
		return false
	}
	var v any
	if err := root.Decode(&v); err != nil {
		l.add(0, "%v", err)
		return false
	}
	// through JSON, so numbers and maps are the types the validator expects
	j, err := json.Marshal(v)
	if err != nil {
		l.add(0, "%v", err)
		return false
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(j))
	if err != nil {
		l.add(0, "%v", err)
		return false
	}
	verr := s.Validate(inst)
	if verr == nil {
		return true
	}
	var ve *jsonschema.ValidationError
	if !errors.As(verr, &ve) {
		l.add(0, "%v", verr)
		return false
	}
	for _, c := range causes(ve) {
		msg := c.msg
		if len(c.path) > 0 {
			msg = strings.Join(c.path, ".") + ": " + msg
		}
		line := lineOf(root, c.path...)
		// an unknown field: point at the field itself, not the object it is in
		if m := extraProp.FindStringSubmatch(c.msg); m != nil {
			line = lineOf(root, append(slices.Clone(c.path), m[1])...)
		}
		l.add(line, "%s", msg)
	}
	return false
}

type cause struct {
	path []string
	msg  string
}

// causes flattens a validation error to its innermost causes - the ones that say what is wrong - one per place.
func causes(ve *jsonschema.ValidationError) []cause {
	byPlace := map[string][]string{}
	var order []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			key := strings.Join(e.InstanceLocation, "\x00")
			if _, ok := byPlace[key]; !ok {
				order = append(order, key)
			}
			msg := e.ErrorKind.LocalizedString(printer)
			if !slices.Contains(byPlace[key], msg) {
				byPlace[key] = append(byPlace[key], msg)
			}
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	out := make([]cause, 0, len(order))
	for _, key := range order {
		var p []string
		if key != "" {
			p = strings.Split(key, "\x00")
		}
		msgs := byPlace[key]
		got, wants := "", []string{}
		for _, m := range msgs {
			mm := gotWant.FindStringSubmatch(m)
			if mm == nil || (got != "" && mm[1] != got) {
				got = ""
				break
			}
			got = mm[1]
			wants = append(wants, mm[2])
		}
		msg := strings.Join(msgs, "; ")
		if got != "" && len(wants) > 1 {
			msg = "got " + got + ", want " + strings.Join(wants, " or ")
		}
		out = append(out, cause{path: p, msg: msg})
	}
	return out
}

// lineOf follows a path of keys and indexes from node and returns the line of the deepest key or item it reaches -
// for a mapping value, the line of its key.
func lineOf(node *yaml.Node, keys ...string) int {
	line := node.Line
	for _, p := range keys {
		var next *yaml.Node
		switch node.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				if node.Content[i].Value == p {
					line, next = node.Content[i].Line, node.Content[i+1]
					break
				}
			}
		case yaml.SequenceNode:
			if i, err := strconv.Atoi(p); err == nil && i >= 0 && i < len(node.Content) {
				next = node.Content[i]
				line = next.Line
			}
		}
		if next == nil {
			return line
		}
		node = next
	}
	return line
}
