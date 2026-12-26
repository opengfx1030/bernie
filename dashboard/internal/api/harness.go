package api

import (
	"errors"
	"net/http"

	"github.com/opengfx1030/bernie/dashboard/internal/httpjson"
	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
)

// GET /api/harness/tools — external benchmark harnesses with availability.
func (h *handler) getBenchTools(w http.ResponseWriter, r *http.Request) {
	httpjson.Write(w, http.StatusOK, map[string]any{"tools": app.HarnessTools(r.Context())})
}

// GET /api/harness/runs — stored external harness runs, newest first.
func (h *handler) getBenchRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := app.HarnessRuns()
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"runs": runs})
}

// GET /api/harness/runs/{id} — one stored harness run with its recent log tail.
func (h *handler) getBenchRun(w http.ResponseWriter, r *http.Request) {
	rec, lines, trunc, err := app.HarnessGet(r.PathValue("id"), 200)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, harness.ErrRunNotFound) {
			status = http.StatusNotFound
		}
		httpjson.Error(w, status, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"run": rec, "lines": lines, "truncated": trunc})
}

type harnessStartReq struct {
	Tool  string   `json:"tool"`
	URL   string   `json:"url"`
	Model string   `json:"model"`
	Tag   string   `json:"tag"`
	Quick bool     `json:"quick"`
	Args  []string `json:"args"`
}

// POST /api/harness/runs — launch an external benchmark harness in the background.
func (h *handler) postBenchRuns(w http.ResponseWriter, r *http.Request) {
	var req harnessStartReq
	if !httpjson.Decode(w, r, &req) {
		return
	}
	if req.Tool == "" {
		httpjson.Error(w, http.StatusBadRequest, "tool is required")
		return
	}
	if req.URL != "" && !app.ServerTarget(r.Context(), req.URL) {
		httpjson.Error(w, http.StatusBadRequest, "url must be a local or attached server")
		return
	}
	rec, err := app.HarnessStart(r.Context(), harness.RunOptions{
		Tool: req.Tool, URL: req.URL, Model: req.Model, Tag: req.Tag, Quick: req.Quick, ExtraArgs: req.Args,
	})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, app.ErrBenchBusy) {
			status = http.StatusConflict
		}
		httpjson.Error(w, status, err.Error())
		return
	}
	httpjson.Write(w, http.StatusAccepted, rec)
}

// POST /api/harness/runs/{id}/cancel — cancel a running harness subprocess.
func (h *handler) postBenchRunCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := app.HarnessCancel(r.PathValue("id"))
	if !ok {
		httpjson.Error(w, http.StatusNotFound, "no running harness run with that id")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"id": id, "cancelled": true})
}

// DELETE /api/harness/runs/{id} — delete a finished harness run.
func (h *handler) deleteBenchRun(w http.ResponseWriter, r *http.Request) {
	id, err := app.HarnessDelete(r.PathValue("id"))
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, harness.ErrRunNotFound):
			status = http.StatusNotFound
		case errors.Is(err, harness.ErrRunActive):
			status = http.StatusConflict
		}
		httpjson.Error(w, status, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]string{"deleted": id})
}

// GET /api/harness/compare?a=<id>&b=<id> — compare two stored harness runs.
func (h *handler) getBenchCompareRuns(w http.ResponseWriter, r *http.Request) {
	a := r.URL.Query().Get("a")
	b := r.URL.Query().Get("b")
	if a == "" || b == "" {
		httpjson.Error(w, http.StatusBadRequest, "query params a and b are required")
		return
	}
	if a == b {
		httpjson.Error(w, http.StatusBadRequest, "query params a and b must differ")
		return
	}
	cmp, err := app.HarnessCompare(a, b)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, harness.ErrRunNotFound) {
			status = http.StatusNotFound
		}
		httpjson.Error(w, status, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, cmp)
}
