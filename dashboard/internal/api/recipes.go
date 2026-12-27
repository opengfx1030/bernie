package api

import (
	"net/http"
	"strings"

	"github.com/opengfx1030/bernie/dashboard/internal/httpjson"
	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/serving/runner"
)

// GET /api/recipes — `bernie recipe list --all --json`.
func (h *handler) getRecipes(w http.ResponseWriter, r *http.Request) {
	l, err := app.RecipeList(true)
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, l)
}

// GET /api/recipes/sync — current community recipe catalog sync status.
func (h *handler) getRecipesSync(w http.ResponseWriter, _ *http.Request) {
	httpjson.Write(w, http.StatusOK, app.RecipeSyncStatus())
}

// POST /api/recipes/sync — `bernie recipe sync --json`.
func (h *handler) postRecipesSync(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source string `json:"source"`
	}
	if r.Body != nil && !httpjson.Decode(w, r, &req) {
		return
	}
	st, err := app.RecipeSync(r.Context(), req.Source)
	if err != nil {
		code := http.StatusBadGateway
		src := strings.TrimSpace(req.Source)
		if src != "" && !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
			code = http.StatusBadRequest
		}
		httpjson.Error(w, code, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, st)
}

// GET /api/recipes/{id}/plan?set=K=V&mode=M&variant=V&latest=1 — `bernie recipe plan --json`.
func (h *handler) getPlan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	latest := q.Get("latest") == "1" || q.Get("latest") == "true"
	p, err := app.Plan(r.Context(), runner.PrepareOptions{
		Recipe: r.PathValue("id"), Mode: q.Get("mode"), Name: q.Get("name"),
		Variant: q.Get("variant"), UseLatestTag: latest, Sets: q["set"],
	})
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, p)
}
