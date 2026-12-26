package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPIValidationAndMethods(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())
	h := smokeHandler(t)

	t.Run("wrong http method is rejected by router", func(t *testing.T) {
		cases := []struct {
			method string
			path   string
			want   int
			says   string
		}{
			{http.MethodPost, "/api/tuning", http.StatusNotFound, "no such endpoint: POST /api/tuning"},
			{http.MethodGet, "/api/chat", http.StatusNotFound, "no such endpoint: GET /api/chat"},
			{http.MethodDelete, "/api/harness/tools", http.StatusNotFound, "no such endpoint: DELETE /api/harness/tools"},
			{http.MethodGet, "/api/bench/ab", http.StatusNotFound, `no benchmark run named \"ab\"`},
			{http.MethodPost, "/api/harness/compare", http.StatusNotFound, "no such endpoint: POST /api/harness/compare"},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Host = "127.0.0.1:7860"
			req.Header.Set("X-Bernie", "1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.says) {
				t.Errorf("%s %s: got %d (%s), want %d containing %q", tc.method, tc.path, w.Code, w.Body.String(), tc.want, tc.says)
			}
		}
	})

	t.Run("harness validation rejects bad json and whitespace fields", func(t *testing.T) {
		for _, body := range []string{`{bad`, `{"tool":"   "}`, `{"tool":""}`, `{"tool":"x","unknown":1}`} {
			w := post(t, h, "/api/harness/runs", body)
			if w.Code != http.StatusBadRequest {
				t.Errorf("POST /api/harness/runs %s: got %d, want 400 (%s)", body, w.Code, w.Body.String())
			}
		}
		for _, path := range []string{
			"/api/harness/compare?a=%20&b=r2",
			"/api/harness/compare?a=r1&b=%20",
			"/api/harness/compare?a=%20r1%20&b=r1",
		} {
			w := get(t, h, path)
			if w.Code != http.StatusBadRequest {
				t.Errorf("GET %s: got %d, want 400 (%s)", path, w.Code, w.Body.String())
			}
		}
	})

	t.Run("harness empty path id returns 400 on direct handler call", func(t *testing.T) {
		ah := &handler{}
		for _, fn := range []func(http.ResponseWriter, *http.Request){
			ah.getBenchRun,
			ah.postBenchRunCancel,
			ah.deleteBenchRun,
		} {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.SetPathValue("id", "   ")
			w := httptest.NewRecorder()
			fn(w, req)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "run id is required") {
				t.Errorf("empty id: got %d %s", w.Code, w.Body.String())
			}
		}
	})

	t.Run("benchrun validation rejects bad json and invalid ab fields", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/bench/r1", strings.NewReader(`{bad`))
		req.Host = "127.0.0.1:7860"
		req.Header.Set("X-Bernie", "1")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid JSON body") {
			t.Errorf("DELETE /api/bench/r1 bad json: got %d %s", w.Code, w.Body.String())
		}

		// Empty body still asks for confirm=true.
		req = httptest.NewRequest(http.MethodDelete, "/api/bench/r1", nil)
		req.Host = "127.0.0.1:7860"
		req.Header.Set("X-Bernie", "1")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "confirm") {
			t.Errorf("DELETE /api/bench/r1 empty body: got %d %s", w.Code, w.Body.String())
		}

		for _, body := range []string{
			`{"base":"   ","cand":"http://127.0.0.1:8000"}`,
			`{"base":"http://127.0.0.1:8000","cand":"   "}`,
			`{"base":"http://127.0.0.1:8000","cand":"http://127.0.0.1:8001","num_prompts":-1}`,
		} {
			w := post(t, h, "/api/bench/ab", body)
			if w.Code != http.StatusBadRequest {
				t.Errorf("POST /api/bench/ab %s: got %d, want 400 (%s)", body, w.Code, w.Body.String())
			}
		}

		ah := &handler{bench: newBenchJobs()}
		for _, fn := range []func(http.ResponseWriter, *http.Request){
			ah.postBenchCancel,
			ah.deleteBench,
			ah.getBenchJob,
			ah.getBenchEvents,
		} {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.SetPathValue("id", "")
			rec := httptest.NewRecorder()
			fn(rec, r)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "run id is required") {
				t.Errorf("benchrun empty id: got %d %s", rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("chat rejects malformed json", func(t *testing.T) {
		w := post(t, h, "/api/chat", `{bad`)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid JSON body") {
			t.Errorf("POST /api/chat bad json: got %d %s", w.Code, w.Body.String())
		}
	})
}
