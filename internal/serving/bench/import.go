package bench

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Import validates a JSON benchmark result produced externally or by another
// bernie host and saves it under <state>/bench.
func Import(data []byte) (*Result, string, error) {
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, "", fmt.Errorf("invalid bench JSON: %w", err)
	}
	if len(r.Cells) == 0 {
		return nil, "", fmt.Errorf("bench result has no cells")
	}
	if !safeResultID(r.ID) {
		return nil, "", fmt.Errorf("invalid result id %q", r.ID)
	}
	if r.Time.IsZero() {
		r.Time = time.Now().UTC()
	}
	path, err := Save(&r)
	if err != nil {
		return nil, "", err
	}
	return &r, path, nil
}

func safeResultID(id string) bool {
	if id == "" {
		return true
	}
	return !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}
