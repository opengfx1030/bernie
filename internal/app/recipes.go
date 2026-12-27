package app

import (
	"context"
	"os"
	"strings"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/host"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/setup"
	"github.com/opengfx1030/bernie/internal/support/config"
)

// RecipeSyncStatus returns the current state of the synced community recipe catalog.
func RecipeSyncStatus() recipe.SyncStatus {
	return recipe.ReadSyncStatus()
}

// RecipeSync fetches and activates a community recipe catalog, resolving the
// source from the explicit argument, BERNIE_RECIPES_URL, config recipes_source,
// or recipe.DefaultSyncURL.
func RecipeSync(ctx context.Context, source string) (recipe.SyncStatus, error) {
	resolved := strings.TrimSpace(source)
	if resolved == "" {
		resolved = strings.TrimSpace(os.Getenv("BERNIE_RECIPES_URL"))
	}
	if resolved == "" {
		cfg, _ := config.Load()
		resolved = strings.TrimSpace(cfg.RecipesSource)
	}
	if resolved == "" {
		resolved = recipe.DefaultSyncURL
	}
	return recipe.Sync(ctx, resolved)
}

// RecipeList is the `recipe list --json` document: every loaded recipe with
// its fit to this host. all includes the recipes that do not fit. Only the
// GPUs the environment leaves visible count for the fit (spec §7.7).
func RecipeList(all bool) (recipe.Listing, error) {
	vis, err := gpu.Visible(root)
	if gpu.Restricted(err) {
		return recipe.Listing{}, err // the restriction names a GPU this host does not have
	}
	return recipe.List(recipe.Load(), fitHost(vis.GPUs), all), nil
}

// Restriction returns the one line that says the environment limits the
// GPUs bernie uses (spec §7.7). It is empty when nothing is restricted.
func Restriction() string {
	r, _ := gpu.EnvRestriction()
	return r.Note()
}

// fitHost is the host a recipe fit compares with: the GPUs, the RAM, the
// free disk of the model cache and the models it holds.
func fitHost(gpus []gpu.GPU) recipe.Host {
	cfg, _ := config.Load()
	hf := cfg.ResolveHFHome()
	return recipe.Host{
		GPUs: gpus, RAMBytes: hostRAM(), DiskFreeBytes: host.FreeBytes(hf),
		Cached: func(model string) bool { return setup.ModelCached(hf, model) },
	}
}

func hostRAM() uint64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	return host.ParseMemTotal(string(b))
}
