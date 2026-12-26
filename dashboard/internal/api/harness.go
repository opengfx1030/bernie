package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/opengfx1030/bernie/dashboard/internal/httpjson"
	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
)

func harnessError(w http.ResponseWriter, err error, defaultStatus int) {
	status := defaultStatus
	switch {
	case errors.Is(err, harness.ErrRunNotFound):
		status = http.StatusNotFound
	case errors.Is(err, harness.ErrRunActive), errors.Is(err, app.ErrBenchBusy):
		status = http.StatusConflict
	}
	httpjson.Error(w, status, err.Error())
}

func requireRunID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpjson.Error(w, http.StatusBadRequest, "run id is required")
		return "", false
	}
	return id, true
}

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
	id, ok := requireRunID(w, r)
	if !ok {
		return
	}
	rec, lines, trunc, err := app.HarnessGet(id, 200)
	if err != nil {
		harnessError(w, err, http.StatusInternalServerError)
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
	req.Tool = strings.TrimSpace(req.Tool)
	req.URL = strings.TrimSpace(req.URL)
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
		harnessError(w, err, http.StatusBadRequest)
		return
	}
	httpjson.Write(w, http.StatusAccepted, rec)
}

// POST /api/harness/runs/{id}/cancel — cancel a running harness subprocess.
func (h *handler) postBenchRunCancel(w http.ResponseWriter, r *http.Request) {
	reqID, ok := requireRunID(w, r)
	if !ok {
		return
	}
	id, ok := app.HarnessCancel(reqID)
	if !ok {
		httpjson.Error(w, http.StatusNotFound, "no running harness run with that id")
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"id": id, "cancelled": true})
}

// DELETE /api/harness/runs/{id} — delete a finished harness run.
func (h *handler) deleteBenchRun(w http.ResponseWriter, r *http.Request) {
	reqID, ok := requireRunID(w, r)
	if !ok {
		return
	}
	id, err := app.HarnessDelete(reqID)
	if err != nil {
		harnessError(w, err, http.StatusBadRequest)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]string{"deleted": id})
}

// GET /api/harness/compare?a=<id>&b=<id> — compare two stored harness runs.
func (h *handler) getBenchCompareRuns(w http.ResponseWriter, r *http.Request) {
	a := strings.TrimSpace(r.URL.Query().Get("a"))
	b := strings.TrimSpace(r.URL.Query().Get("b"))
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
		harnessError(w, err, http.StatusBadRequest)
		return
	}
	httpjson.Write(w, http.StatusOK, cmp)
}
