package http

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/lookout/internal/graph"
)

// The map's pages say in words what the drawing shows, and its data is only as open as the page (UAT 4.1, 4.3).
func TestMapPages(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/repo")); err != nil {
		t.Fatal(err)
	}
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	s, _ := pagesServerAt(t, root)
	body := get(t, s, "localhost:8686", "/p/example/ledger/map").Body.String()
	contains(t, "map", body, `data-graph="/p/example/ledger/graph.json"`, "/static/dist/map.", "As a list", "blocked", "needs 1.2, parcel 1.1", `data-map="criteria"`)
	all := get(t, s, "localhost:8686", "/map").Body.String()
	contains(t, "portfolio map", all, `data-graph="/graph.json"`, "pantry", "parcel")
	if strings.Contains(all, `data-map="criteria"`) {
		t.Error("the portfolio offers criteria, and has none")
	}
	var g graph.Graph
	w := get(t, s, "localhost:8686", "/p/example/ledger/graph.json")
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || len(g.Nodes) == 0 || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("graph.json: %v, %d nodes", err, len(g.Nodes))
	}
	for _, p := range []string{"/p/example/nothing/map", "/p/example/nothing/graph.json"} {
		if c := get(t, s, "localhost:8686", p).Code; c != 404 {
			t.Errorf("%s: %d", p, c)
		}
	}
	if strings.Contains(get(t, s, "localhost:8686", "/p/example/shared").Body.String(), "shared/map") {
		t.Error("a project with no steps has a Map tab")
	}
}
