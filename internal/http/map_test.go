package http

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/overwatch/internal/graph"
)

// The map's pages say in words what the drawing shows, and its data is only as open as the page (UAT 4.1, 4.3).
func TestIcons(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/repo")); err != nil {
		t.Fatal(err)
	}
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	s, _ := pagesServerAt(t, root)
	contains(t, "head", get(t, s, "localhost:8686", "/").Body.String(), `rel="icon" href="/static/icons/icon.svg"`, `rel="manifest" href="/static/icons/manifest.json"`)
	b, err := os.ReadFile("../../web/static/icons/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Icons []struct{ Src string } }
	if err := json.Unmarshal(b, &m); err != nil || len(m.Icons) == 0 {
		t.Fatalf("manifest.json: %v, %d icons", err, len(m.Icons))
	}
	for _, i := range m.Icons {
		if _, err := os.Stat("../../web/static/icons/" + i.Src); err != nil {
			t.Error(err)
		}
	}
}

func TestMapPages(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/repo")); err != nil {
		t.Fatal(err)
	}
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	s, _ := pagesServerAt(t, root)
	body := get(t, s, "localhost:8686", "/p/example/ledger/phases/map").Body.String()
	contains(t, "map", body, `data-graph="/p/example/ledger/graph.json"`, "/static/dist/map.", `href="/p/example/ledger/phases"`, `data-map="criteria"`, `class="canvas"`)
	contains(t, "list", get(t, s, "localhost:8686", "/p/example/ledger/phases").Body.String(), "blocked", "needs 1.2, rollouts 1.1", `href="/p/example/ledger/phases/map"`, "<footer")
	list := get(t, s, "localhost:8686", "/p/example/ledger/phases").Body.String()
	if n := strings.Count(list, `<li class="now">`); n != 1 || !strings.Contains(list, `<li class="finished">`) {
		t.Errorf("the list has %d current steps, want 1, and its finished ones marked", n)
	}
	all := get(t, s, "localhost:8686", "/phases/map").Body.String()
	contains(t, "portfolio map", all, `data-graph="/graph.json"`)
	contains(t, "portfolio list", get(t, s, "localhost:8686", "/phases").Body.String(), "certs", "rollouts")
	if strings.Contains(all, `data-map="criteria"`) {
		t.Error("the portfolio offers criteria, and has none")
	}
	var g graph.Graph
	w := get(t, s, "localhost:8686", "/p/example/ledger/graph.json")
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || len(g.Nodes) == 0 || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("graph.json: %v, %d nodes", err, len(g.Nodes))
	}
	for from, to := range map[string]string{"/map": "/phases/map", "/list": "/phases", "/p/example/ledger/map?v=a%2Fb": "/p/example/ledger/phases/map?v=a%2Fb", "/p/example/ledger/list": "/p/example/ledger/phases"} {
		if w := get(t, s, "localhost:8686", from); w.Code != 301 || w.Header().Get("Location") != to {
			t.Errorf("%s: %d to %q, want %q", from, w.Code, w.Header().Get("Location"), to)
		}
	}
	for _, p := range []string{"/p/example/nothing/phases/map", "/p/example/nothing/phases", "/p/example/nothing/graph.json"} {
		if c := get(t, s, "localhost:8686", p).Code; c != 404 {
			t.Errorf("%s: %d", p, c)
		}
	}
	if strings.Contains(get(t, s, "localhost:8686", "/p/example/shared").Body.String(), "shared/phases") {
		t.Error("a project with no steps has a Phases tab")
	}
}
