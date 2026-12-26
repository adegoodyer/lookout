package statefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	got := map[string]int{"was": 1}
	if err := Load(path, &got); err != nil || got["was"] != 1 {
		t.Fatalf("a missing file: %v %v", got, err)
	}
	if err := Save(path, map[string]int{"n": 2}); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &got); err != nil || got["n"] != 2 {
		t.Fatalf("saved: %v %v", got, err)
	}
	if i, _ := os.Stat(path); i.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v", i.Mode())
	}
}

func TestLoadPutsABadFileAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(path, []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	var v map[string]int
	if Load(path, &v) == nil {
		t.Error("no error for a bad file")
	}
	if b, _ := os.ReadFile(path + ".bad"); string(b) != "{half" {
		t.Errorf("put aside: %q", b)
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	if err := Check(dir); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Error("it left a file behind")
	}
	if Check(filepath.Join(dir, "missing")) == nil {
		t.Error("a missing folder passed")
	}
}
