package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opengfx1030/bernie/internal/support/paths"
)

// RunsDir returns <state>/bench/runs.
func RunsDir() string { return filepath.Join(paths.State(), "bench", "runs") }

func runDir(id string) string { return filepath.Join(RunsDir(), id) }

func safeRunID(id string) bool {
	if id == "" || id == "." || id == ".." || strings.TrimSpace(id) != id {
		return false
	}
	if strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") || strings.ContainsRune(id, 0) {
		return false
	}
	return filepath.Base(id) == id
}

func saveRecord(r *RunRecord) error {
	if !safeRunID(r.ID) {
		return fmt.Errorf("invalid run id %q", r.ID)
	}
	dir, err := paths.Ensure(runDir(r.ID))
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "run.json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ListRuns returns stored harness runs, newest first.
func ListRuns() ([]RunRecord, error) {
	entries, err := os.ReadDir(RunsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RunRecord{}, nil
		}
		return nil, err
	}
	out := make([]RunRecord, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(RunsDir(), e.Name(), "run.json"))
		if err != nil {
			continue
		}
		var r RunRecord
		if json.Unmarshal(data, &r) == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func resolveRunID(id string) (string, error) {
	if !safeRunID(id) {
		return "", fmt.Errorf("invalid run id %q", id)
	}
	if st, err := os.Stat(filepath.Join(runDir(id), "run.json")); err == nil && !st.IsDir() {
		return id, nil
	}
	runs, err := ListRuns()
	if err != nil {
		return "", err
	}
	var matches []string
	for _, r := range runs {
		if strings.HasPrefix(r.ID, id) {
			matches = append(matches, r.ID)
		}
	}
	switch len(matches) {
	case 0:
		return "", ErrRunNotFound
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("run id prefix %q matches %d runs", id, len(matches))
	}
}

// GetRun returns a stored harness run by exact id or unique prefix.
func GetRun(id string) (*RunRecord, error) {
	realID, err := resolveRunID(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(runDir(realID), "run.json"))
	if err != nil {
		return nil, err
	}
	var r RunRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Logs returns up to the last tail lines of a run's output.log.
func Logs(id string, tail int) ([]string, bool, error) {
	r, err := GetRun(id)
	if err != nil {
		return nil, false, err
	}
	if r.LogFile == "" {
		return []string{}, false, nil
	}
	data, err := os.ReadFile(r.LogFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, false, nil
		}
		return nil, false, err
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return []string{}, false, nil
	}
	lines := strings.Split(text, "\n")
	truncated := false
	if tail > 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
		truncated = true
	}
	return lines, truncated, nil
}

// Delete removes a finished harness run directory.
func Delete(id string) (string, error) {
	realID, err := resolveRunID(id)
	if err != nil {
		return "", err
	}
	r, err := GetRun(realID)
	if err != nil {
		return "", err
	}
	if r.Status == StatusRunning {
		return "", ErrRunActive
	}
	if err := os.RemoveAll(runDir(realID)); err != nil {
		return "", err
	}
	return realID, nil
}
