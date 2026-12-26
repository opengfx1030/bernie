package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
)

func TestHarnessEndpoints(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("BERNIE_CONFIG_DIR", cfg)
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	h := smokeHandler(t)

	script := filepath.Join(t.TempDir(), "fake.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ok\nprintf '{\"specbench\":{\"coding\":[{\"server_decode_tok_s\":77,\"acceptance_rate\":0.5,\"ttft_s\":0.2}]}}\\n' > \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(harness.ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	yamlBody := "id: fake-tool\nname: Fake\nkind: spec\ncommand: [\"" + script + "\", \"{url}\", \"{out}\"]\nparser: specbench\n"
	if err := os.WriteFile(filepath.Join(harness.ConfigDir(), "fake.yaml"), []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}

	w := get(t, h, "/api/harness/tools")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"fake-tool"`) {
		t.Fatalf("tools: %d %s", w.Code, w.Body.String())
	}

	// Refuse remote unattached targets.
	req := httptest.NewRequest(http.MethodPost, "/api/harness/runs", strings.NewReader(`{"tool":"fake-tool","url":"http://example.invalid:8000"}`))
	req.Host = "127.0.0.1:7860"
	req.Header.Set("X-Bernie", "1")
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("disallowed target: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/harness/runs", strings.NewReader(`{"tool":"fake-tool","url":"http://127.0.0.1:8000","model":"m"}`))
	req.Host = "127.0.0.1:7860"
	req.Header.Set("X-Bernie", "1")
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var started harness.RunRecord
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		w = get(t, h, "/api/harness/runs/"+started.ID)
		if w.Code == http.StatusOK && strings.Contains(w.Body.String(), `"done"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), `"done"`) || !strings.Contains(w.Body.String(), `77.0`) {
		t.Fatalf("finished run: %d %s", w.Code, w.Body.String())
	}
	delReq := httptest.NewRequest(http.MethodDelete, "/api/harness/runs/"+started.ID, nil)
	delReq.Host = "127.0.0.1:7860"
	delReq.Header.Set("X-Bernie", "1")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, delReq)
	if w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
}

func TestHarnessCompareEndpoint(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("BERNIE_CONFIG_DIR", cfg)
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	h := smokeHandler(t)

	for _, path := range []string{
		"/api/harness/compare",
		"/api/harness/compare?a=only-a",
		"/api/harness/compare?b=only-b",
		"/api/harness/compare?a=same&b=same",
	} {
		w := get(t, h, path)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400 (%s)", path, w.Code, w.Body.String())
		}
	}

	w := get(t, h, "/api/harness/compare?a=missing-a&b=missing-b")
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing ids: got %d, want 404 (%s)", w.Code, w.Body.String())
	}

	if err := os.MkdirAll(harness.ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "fake.sh")
	body := "#!/bin/sh\nprintf '{\"specbench\":{\"coding\":[{\"server_decode_tok_s\":%s,\"acceptance_rate\":0.5,\"ttft_s\":0.2}]}}\\n' \"$1\" > \"$2\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	yamlBody := "id: fake-cmp\nname: FakeCmp\nkind: spec\ncommand: [\"" + script + "\", \"{tag}\", \"{out}\"]\nparser: specbench\n"
	if err := os.WriteFile(filepath.Join(harness.ConfigDir(), "fake-cmp.yaml"), []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}

	startRun := func(tag string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/harness/runs", strings.NewReader(`{"tool":"fake-cmp","url":"http://127.0.0.1:8000","model":"m","tag":"`+tag+`"}`))
		req.Host = "127.0.0.1:7860"
		req.Header.Set("X-Bernie", "1")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("start(%s): %d %s", tag, rec.Code, rec.Body.String())
		}
		var started harness.RunRecord
		if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			gw := get(t, h, "/api/harness/runs/"+started.ID)
			if gw.Code == http.StatusOK && strings.Contains(gw.Body.String(), `"done"`) {
				return started.ID
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("run %s did not finish in time", started.ID)
		return ""
	}

	idA := startRun("50")
	idB := startRun("60")

	w = get(t, h, "/api/harness/compare?a="+idA+"&b="+idB)
	if w.Code != http.StatusOK {
		t.Fatalf("compare: %d %s", w.Code, w.Body.String())
	}
	var cmp harness.Comparison
	if err := json.Unmarshal(w.Body.Bytes(), &cmp); err != nil {
		t.Fatalf("unmarshal compare: %v", err)
	}
	if !cmp.SameTool || cmp.Base.ID != idA || cmp.Cand.ID != idB {
		t.Errorf("compare refs = %+v", cmp)
	}
	if len(cmp.Headlines) == 0 || cmp.Headlines[0].Metric != "decode_c1_tok_s" || cmp.Headlines[0].Verdict != "better" {
		t.Errorf("headlines = %+v", cmp.Headlines)
	}
	if len(cmp.Rows) != 1 || cmp.Rows[0].Group != "specbench/coding" || cmp.Rows[0].Decode == nil || cmp.Rows[0].Decode.Verdict != "better" {
		t.Errorf("rows = %+v", cmp.Rows)
	}
}
