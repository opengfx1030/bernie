package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

func writeLocalRecipeCatalog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	recDir := filepath.Join(dir, "recipes", "vllm-rdna", "fam", "Mod")
	if err := os.MkdirAll(recDir, 0o755); err != nil {
		t.Fatal(err)
	}
	lock := "vllm-rdna\thttps://example/v\tmain@abc\tghcr.io/example/vllm:1\n"
	if err := os.WriteFile(filepath.Join(dir, "engines.lock"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	envBody := "# Demo recipe\nSERVED_NAME=demo\nHOST=127.0.0.1\nPORT=18000\nTP=1\n"
	yamlBody := "served-model-name: \"${SERVED_NAME}\"\nhost: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\n"
	if err := os.WriteFile(filepath.Join(recDir, "demo.env"), []byte(envBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(recDir, "demo.yaml"), []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRecipesSyncEndpoints(t *testing.T) {
	t.Setenv("BERNIE_DATA_DIR", t.TempDir())
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	t.Setenv("BERNIE_RECIPES", "")
	t.Setenv("BERNIE_BUILTIN_RECIPES", "")
	t.Setenv("BERNIE_RECIPES_URL", "")

	mux := http.NewServeMux()
	Register(mux, Options{Telemetry: fakeTelemetry{}})

	// Before sync, GET /api/recipes/sync reports inactive.
	w := get(t, mux, "/api/recipes/sync")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/recipes/sync: status %d: %s", w.Code, w.Body.String())
	}
	var st recipe.SyncStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.Active {
		t.Fatalf("expected inactive sync status before sync, got %+v", st)
	}

	// Sync against local directory fixture.
	src := writeLocalRecipeCatalog(t)
	body, err := json.Marshal(map[string]string{"source": src})
	if err != nil {
		t.Fatal(err)
	}
	w = post(t, mux, "/api/recipes/sync", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/recipes/sync: status %d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode synced status: %v", err)
	}
	if !st.Active || st.RecipeCount != 1 {
		t.Fatalf("expected active sync with 1 recipe, got %+v", st)
	}

	// Subsequent GET reflects the active synced catalog.
	w = get(t, mux, "/api/recipes/sync")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/recipes/sync after sync: status %d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status after sync: %v", err)
	}
	if !st.Active || st.RecipeCount != 1 || st.SHA256 == "" {
		t.Fatalf("unexpected status after sync: %+v", st)
	}

	// Invalid local source returns 400.
	badBody, _ := json.Marshal(map[string]string{"source": filepath.Join(t.TempDir(), "missing")})
	w = post(t, mux, "/api/recipes/sync", string(badBody))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/recipes/sync missing path: got %d, want 400: %s", w.Code, w.Body.String())
	}

	// Empty body falls through to env/config source (here a local missing path -> 502).
	t.Setenv("BERNIE_RECIPES_URL", filepath.Join(t.TempDir(), "missing-env"))
	w = post(t, mux, "/api/recipes/sync", "")
	if w.Code != http.StatusBadGateway {
		t.Fatalf("POST /api/recipes/sync empty body with bad env: got %d, want 502: %s", w.Code, w.Body.String())
	}
}
