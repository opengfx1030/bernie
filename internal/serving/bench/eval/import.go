package eval

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Import validates an external or saved eval JSON result and stores it under
// <state>/bench/eval so the CLI and Quality tab can inspect it.
func Import(data []byte) (*Result, string, error) {
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, "", fmt.Errorf("invalid eval JSON: %w", err)
	}
	if len(r.Summary) == 0 && len(r.Cases) == 0 {
		return nil, "", fmt.Errorf("eval result has no summary or cases")
	}
	if !safeEvalID(r.ID) {
		return nil, "", fmt.Errorf("invalid eval id %q", r.ID)
	}
	if r.Time.IsZero() {
		r.Time = time.Now().UTC()
	}
	if r.ID == "" {
		r.ID = newResult(r.Options, r.URL).ID
	}
	if r.Status == "" {
		r.Status = "done"
	}
	if r.Version == "" {
		r.Version = Version
	}
	path, err := Save(&r)
	if err != nil {
		return nil, "", err
	}
	return &r, path, nil
}

func safeEvalID(id string) bool {
	if id == "" {
		return true
	}
	return !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}
