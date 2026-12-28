package qualify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/opengfx1030/bernie/internal/support/paths"
)

// Dir returns where qualification results are stored: <state>/bench/qualify.
func Dir() string {
	return filepath.Join(paths.State(), "bench", "qualify")
}

func validID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	if strings.ContainsAny(id, `/\*?[]`) {
		return false
	}
	return filepath.Base(id) == id
}

// Save writes r atomically to <state>/bench/qualify/<id>.json and returns its path.
func Save(r *Result) (string, error) {
	if r == nil {
		return "", errors.New("qualify result is nil")
	}
	if r.Time.IsZero() {
		r.Time = time.Now().UTC()
	}
	if r.ID == "" {
		r.ID = newResultID(r.Time.UTC(), r.URL, r.Model, 0)
	}
	if !validID(r.ID) {
		return "", fmt.Errorf("invalid qualify result id %q", r.ID)
	}
	dir, err := paths.Ensure(Dir())
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".qualify-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", err
	}
	path := filepath.Join(dir, r.ID+".json")
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return "", err
	}
	return path, nil
}

// List returns all saved qualification results, oldest first.
// Unreadable files are skipped.
func List() ([]Result, error) {
	files, err := filepath.Glob(filepath.Join(Dir(), "*.json"))
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(files))
	for _, f := range files {
		r, err := loadResult(f)
		if err != nil {
			continue
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.Before(out[j].Time)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Get returns the qualification result with the given id, or the unique
// saved result whose id starts with id.
func Get(id string) (*Result, error) {
	if !validID(id) {
		return nil, fmt.Errorf("invalid qualify result id %q", id)
	}
	r, err := loadResult(filepath.Join(Dir(), id+".json"))
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files, _ := filepath.Glob(filepath.Join(Dir(), id+"*.json"))
	switch len(files) {
	case 0:
		return nil, fmt.Errorf("no qualify result %q", id)
	case 1:
		return loadResult(files[0])
	default:
		return nil, fmt.Errorf("qualify result id %q is ambiguous (%d matches)", id, len(files))
	}
}

func loadResult(path string) (*Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &r, nil
}

func newResultID(t time.Time, url, model string, nonce uint32) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d|%s|%s|%d", t.UnixNano(), url, model, nonce)
	return t.Format("20060102T150405Z") + "-" + hex.EncodeToString(h.Sum(nil))[:6]
}
