package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetTuning(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())

	mux := http.NewServeMux()
	Register(mux, Options{Telemetry: fakeTelemetry{}})

	w := get(t, mux, "/api/tuning")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/tuning: status %d: %s", w.Code, w.Body.String())
	}

	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v\n%s", err, w.Body.String())
	}

	if _, ok := body["status"]; !ok {
		t.Fatalf("missing \"status\" key in response: %s", w.Body.String())
	}
	rawProfiles, ok := body["profiles"]
	if !ok {
		t.Fatalf("missing \"profiles\" key in response: %s", w.Body.String())
	}

	var profiles []map[string]any
	if err := json.Unmarshal(rawProfiles, &profiles); err != nil {
		t.Fatalf("\"profiles\" is not a JSON array: %v\n%s", err, string(rawProfiles))
	}
	if len(profiles) < 1 {
		t.Fatalf("expected at least 1 built-in profile, got %d: %s", len(profiles), string(rawProfiles))
	}
}
