package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/support/config"
)

func TestPreferenceNamesSurviveRedactionAndSave(t *testing.T) {
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())
	t.Setenv("BERNIE_VENV", "")
	t.Setenv("VIRTUAL_ENV", "")
	const token = "private-fleet-token-must-not-leak"
	if err := config.Save(config.Config{
		Mode: "host", Venv: filepath.Join(t.TempDir(), "venv"),
		Fleet: []config.FleetEntry{{Name: "peer", URL: "http://127.0.0.1:7869", Token: token}},
	}); err != nil {
		t.Fatal(err)
	}
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	request := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/prefs", strings.NewReader(body))
		r.Host = "127.0.0.1:7860"
		r.Header.Set("X-Bernie", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, mode string) {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("preferences: %d %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), token) {
			t.Fatal("preferences leaked the fleet credential")
		}
		var doc app.PrefsReport
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		for _, item := range doc.Items {
			if item.Key == "mode" {
				if item.Value != mode || item.Resolved != mode {
					t.Fatalf("mode preference = %+v, want %s", item, mode)
				}
				return
			}
		}
		t.Fatal("the mode setting cannot be identified in the redacted response")
	}
	check(request(http.MethodGet, ""), "host")
	check(request(http.MethodPut, `{"name":"mode","value":"container"}`), "container")
	check(request(http.MethodGet, ""), "container")
	if w := request(http.MethodPut, `{"key":"mode","value":"host"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("obsolete preference field accepted: %d", w.Code)
	}
	cfg, err := config.Load()
	if err != nil || cfg.Mode != "container" {
		t.Fatalf("saved preference = %q, %v", cfg.Mode, err)
	}
}
