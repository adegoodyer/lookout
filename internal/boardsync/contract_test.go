// Package boardsync holds the board-sync/v1 contract's tests: a small receiver written from docs/board-sync.md and its
// schema alone, put through examples/board-sync/cases.json (UAT 5.13).
package boardsync

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/adegoodyer/overwatch/schema"
)

const (
	examples = "../../examples/board-sync"
	token    = "test-token" //nolint:gosec // made up
)

type link struct{ Name, URL string }

type item struct {
	ID, Text string
	Done     bool
}

type card struct {
	ID, Title, Description string
	Done                   bool
	DoneOn                 string `json:"done_on"`
	Links                  []link
	Checklist              []item
}

type list struct {
	ID, Title string
	Cards     []card
}

type body struct {
	Board struct{ Title string }
	Lists []list
}

type counts struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Completed int `json:"completed"`
	Reopened  int `json:"reopened"`
	Archived  int `json:"archived"`
}

type answer struct {
	Changed bool   `json:"changed"`
	Cards   counts `json:"cards"`
}

type kept struct {
	card
	list     string
	archived bool
}

type synced struct {
	last  body
	cards map[string]*kept
}

// receiver is the smallest app that follows the contract: it keeps its boards in memory.
type receiver struct {
	schema *jsonschema.Schema
	boards map[string]*synced
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	refuse := func(status int, detail string) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"title": http.StatusText(status), "status": status, "detail": detail})
	}
	if r.Header.Get("Authorization") != "Bearer "+token {
		refuse(http.StatusUnauthorized, "no valid token")
		return
	}
	id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/boards"), "/")
	switch {
	case r.Method == http.MethodGet && id == "":
		type entry struct {
			ID string `json:"id"`
		}
		all := []entry{}
		for b := range rc.boards {
			all = append(all, entry{b})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"boards": all})
	case r.Method == http.MethodDelete:
		delete(rc.boards, id)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPut:
		raw, _ := io.ReadAll(r.Body)
		b, problem := rc.read(raw)
		if problem != "" {
			refuse(http.StatusUnprocessableEntity, problem)
			return
		}
		have := rc.boards[id]
		status := http.StatusOK
		if have == nil {
			if r.Header.Get("If-Match") == "*" {
				refuse(http.StatusPreconditionFailed, "no such board")
				return
			}
			have, status = &synced{cards: map[string]*kept{}}, http.StatusCreated
			rc.boards[id] = have
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(have.apply(b))
	default:
		refuse(http.StatusMethodNotAllowed, r.Method)
	}
}

func (rc *receiver) read(raw []byte) (b body, problem string) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return b, err.Error()
	}
	if err := rc.schema.Validate(doc); err != nil {
		return b, err.Error()
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, err.Error()
	}
	seen := map[string]bool{}
	once := func(kind, id string) {
		if seen[kind+id] {
			problem = "two " + kind + "s have the id " + id
		}
		seen[kind+id] = true
	}
	for _, l := range b.Lists {
		once("list", l.ID)
		for _, c := range l.Cards {
			once("card", c.ID)
			for _, i := range c.Checklist {
				once("item", i.ID)
			}
		}
	}
	return b, problem
}

// apply makes the board match and counts the cards it touched.
func (s *synced) apply(b body) answer {
	a := answer{Changed: !reflect.DeepEqual(s.last, b)}
	sent := map[string]bool{}
	for _, l := range b.Lists {
		for _, c := range l.Cards {
			sent[c.ID] = true
			old := s.cards[c.ID]
			if old == nil || old.archived {
				a.Cards.Created++
			} else {
				if c.Done && !old.Done {
					a.Cards.Completed++
				}
				if !c.Done && old.Done {
					a.Cards.Reopened++
				}
				was, now := old.card, c
				was.Done, was.DoneOn, now.Done, now.DoneOn = false, "", false, ""
				if old.list != l.ID || !reflect.DeepEqual(was, now) {
					a.Cards.Updated++
				}
			}
			s.cards[c.ID] = &kept{card: c, list: l.ID}
		}
	}
	for id, c := range s.cards {
		if !sent[id] && !c.archived {
			c.archived = true
			a.Cards.Archived++
		}
	}
	s.last = b
	return a
}

func compiled(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.BoardSync))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schema.BoardSyncURL, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(schema.BoardSyncURL)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func example(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(examples, name)) //nolint:gosec // the repo's own examples
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReceiverFromTheContract(t *testing.T) {
	var cases struct {
		ID    string
		Steps []struct {
			Name, Method, Body string
			Status             int
			Token              *bool
			IfMatch            bool `json:"if_match"`
			Boards, Archived   []string
			Changed            *bool
			Cards              counts
		}
	}
	if err := json.Unmarshal(example(t, "cases.json"), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Steps) < 10 {
		t.Fatalf("only %d steps", len(cases.Steps))
	}
	rc := &receiver{schema: compiled(t), boards: map[string]*synced{}}
	for _, st := range cases.Steps {
		path, sent := "/boards", []byte(nil)
		if st.Method != http.MethodGet {
			path += "/" + cases.ID
		}
		if st.Body != "" {
			sent = example(t, st.Body)
		}
		r := httptest.NewRequest(st.Method, path, bytes.NewReader(sent))
		if st.Token == nil || *st.Token {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if st.IfMatch {
			r.Header.Set("If-Match", "*")
		}
		w := httptest.NewRecorder()
		rc.ServeHTTP(w, r)
		if w.Code != st.Status {
			t.Fatalf("%s: got %d, want %d: %s", st.Name, w.Code, st.Status, w.Body)
		}
		if st.Boards != nil {
			var got struct{ Boards []struct{ ID string } }
			_ = json.Unmarshal(w.Body.Bytes(), &got)
			ids := []string{}
			for _, b := range got.Boards {
				ids = append(ids, b.ID)
			}
			if !slices.Equal(ids, st.Boards) {
				t.Errorf("%s: boards %v, want %v", st.Name, ids, st.Boards)
			}
		}
		if st.Changed == nil {
			continue
		}
		var got answer
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Changed != *st.Changed || got.Cards != st.Cards {
			t.Errorf("%s: answered %+v, want changed %v and %+v", st.Name, got, *st.Changed, st.Cards)
		}
		if st.Archived != nil {
			gone := []string{}
			for id, c := range rc.boards[cases.ID].cards {
				if c.archived {
					gone = append(gone, id)
				}
			}
			slices.Sort(gone)
			if !slices.Equal(gone, st.Archived) {
				t.Errorf("%s: archived %v, want %v", st.Name, gone, st.Archived)
			}
		}
	}
}

// What the schema refuses by itself, each made from the export by one change.
func TestSchemaRefuses(t *testing.T) {
	s := compiled(t)
	for name, change := range map[string]func(b, c map[string]any){
		"no version":            func(b, _ map[string]any) { delete(b, "version") },
		"no lists":              func(b, _ map[string]any) { delete(b, "lists") },
		"an empty title":        func(_, c map[string]any) { c["title"] = "" },
		"no done":               func(_, c map[string]any) { delete(c, "done") },
		"an id with a space":    func(_, c map[string]any) { c["id"] = "step 1" },
		"a day that isn't one":  func(_, c map[string]any) { c["done_on"] = "yesterday" },
		"done_on but not done":  func(_, c map[string]any) { c["done"] = false },
		"a description too big": func(_, c map[string]any) { c["description"] = strings.Repeat("a", 10001) },
	} {
		var b map[string]any
		if err := json.Unmarshal(example(t, "1-export.json"), &b); err != nil {
			t.Fatal(err)
		}
		c := b["lists"].([]any)[2].(map[string]any)["cards"].([]any)[0].(map[string]any)
		if err := s.Validate(b); err != nil {
			t.Fatal(err)
		}
		change(b, c)
		if s.Validate(b) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The board shown in docs/board-sync.md is one a receiver accepts.
func TestDocsExample(t *testing.T) {
	doc, err := os.ReadFile("../../docs/board-sync.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(doc), "```json\n")
	block, _, ok := strings.Cut(after, "\n```")
	if !ok || !strings.Contains(block, `"version"`) {
		t.Fatal("the first JSON block isn't the board")
	}
	if _, problem := (&receiver{schema: compiled(t)}).read([]byte(block)); problem != "" {
		t.Error(problem)
	}
}
