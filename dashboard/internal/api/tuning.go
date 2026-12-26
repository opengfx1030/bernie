package api

import (
	"net/http"

	"github.com/opengfx1030/bernie/dashboard/internal/httpjson"
	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/serving/tuning"
)

// GET /api/tuning — TunableOp status and built-in profiles.
func (h *handler) getTuning(w http.ResponseWriter, r *http.Request) {
	st, err := app.TunableOpStatus("")
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	profiles, err := tuning.Profiles()
	if err != nil {
		httpjson.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{
		"status":   st,
		"profiles": profiles,
	})
}
