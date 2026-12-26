package prompts

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrompts(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"asked", "answers"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	id := func(c string) string { return strings.Repeat(c, 32) }
	put := func(name, body string, age time.Duration) {
		t.Helper()
		path := filepath.Join(dir, "asked", name+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(i, more string) string {
		return `{"id":"` + i + `","session":"s","tool":"Bash","since":"2027-01-10T09:00:00Z"` + more + `}`
	}
	put(id("a"), ask(id("a"), ""), 0)
	put(id("b"), ask(id("b"), `,"too_long":true`), 0)
	put(id("c"), ask(id("c"), ""), time.Minute) // its hook is gone
	put(id("d"), ask(id("a"), ""), 0)           // says it is another
	put("short", ask("short", ""), 0)
	put(id("e"), "{half", 0)
	r := New(dir, slog.New(slog.DiscardHandler), func() {})
	if c := r.Current(); len(c) != 2 || c[0].ID != id("a") || c[1].ID != id("b") {
		t.Fatalf("open: %+v", c)
	}
	for _, i := range []string{id("c"), id("f"), "../../x", ""} {
		if ok, err := r.Answer(i, true); ok || err != nil {
			t.Errorf("answered %q: %v %v", i, ok, err)
		}
	}
	if ok, _ := r.Answer(id("b"), true); ok {
		t.Error("allowed one that wasn't shown whole")
	}
	if ok, err := r.Answer(id("a"), true); !ok || err != nil {
		t.Fatalf("allow: %v %v", ok, err)
	}
	if ok, _ := r.Answer(id("a"), false); ok {
		t.Error("answered twice")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "answers", id("a")+".json")); string(b) != `{"allow":true,"id":"`+id("a")+`"}` {
		t.Errorf("the answer: %s", b)
	}
	if c := r.Current(); len(c) != 1 || c[0].ID != id("b") {
		t.Errorf("after the answer: %+v", c)
	}
	if files, _ := os.ReadDir(filepath.Join(dir, "answers")); len(files) != 1 {
		t.Errorf("%d answers", len(files))
	}
}

func TestReplies(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"asked", "answers"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	id := strings.Repeat("a", 32)
	body := `{"id":"` + id + `","session":"s","tool":"AskUserQuestion","questions":[{"question":"One?","options":[{"label":"a"},{"label":"b"}]},{"question":"Many?","multi":true,"options":[{"label":"c"},{"label":"d"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "asked", id+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	r := New(dir, slog.New(slog.DiscardHandler), func() {})
	if ok, _ := r.Answer(id, true); ok {
		t.Error("a question was answered with allow")
	}
	one, many := Reply{Picks: []int{1}}, Reply{Picks: []int{0, 1}, Text: "more"}
	for _, wrong := range [][]Reply{nil, {one}, {one, {}}, {{Picks: []int{2}}, many}, {{Picks: []int{-1}}, many}, {{Picks: []int{0, 1}}, many}, {{Picks: []int{0}, Text: "x"}, many}, {one, {Picks: []int{0, 0}}}} {
		if ok, err := r.Reply(id, wrong); ok || err != nil {
			t.Errorf("%v: %v %v", wrong, ok, err)
		}
	}
	if ok, err := r.Reply(id, []Reply{one, many}); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "answers", id+".json")); string(b) != `{"id":"`+id+`","picks":[[1],[0,1]],"texts":["","more"]}` {
		t.Errorf("the answer: %s", b)
	}
}
