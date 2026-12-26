// Package statefile keeps the little Overwatch must remember across restarts, one JSON file each, in the folder
// OVERWATCH_STATE_DIR names.
package statefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Check says whether files can be written in dir.
func Check(dir string) error {
	f, err := os.CreateTemp(dir, ".check-*")
	if err != nil {
		return err
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

// Load reads path into v; a missing file leaves v alone. One that can't be understood is put aside as <path>.bad, so
// the next Save doesn't destroy it.
func Load(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // a file in the folder the settings name
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.Join(fmt.Errorf("%s isn't readable JSON, so it was put aside as .bad", filepath.Base(path)), os.Rename(path, path+".bad"))
	}
	return nil
}

// Save replaces path with v in one step, so a crash leaves the old file or the new one and never half of either.
func Save(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*") // readable by its owner alone
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
