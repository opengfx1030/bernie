package mcp

import (
	"context"

	"github.com/opengfx1030/bernie/internal/app"
	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
	"github.com/opengfx1030/bernie/internal/serving/runner"
)

type harnessCompareIn struct {
	A string `json:"a" jsonschema:"baseline harness run id (harness_runs)"`
	B string `json:"b" jsonschema:"candidate harness run id (harness_runs)"`
}

func registerHarnessRead(s *Server) {
	ro := func(name, desc string) spec { return spec{name: name, desc: desc} }

	addTool[noIn, []runner.Found](s, ro("discover", "Discover running inference servers on this host (bernie attach --scan). Read-only."), nil,
		func(ctx context.Context, _ *call, _ noIn) (any, error) { return app.Discover(ctx) })

	addTool[noIn, []harness.Tool](s, ro("harness_tools", "List built-in and user-configured external benchmark harnesses with host availability (bernie bench tools)."), nil,
		func(ctx context.Context, _ *call, _ noIn) (any, error) { return app.HarnessTools(ctx), nil })

	addTool[noIn, []harness.RunRecord](s, ro("harness_runs", "List saved external benchmark harness runs, newest first (bernie bench runs)."), nil,
		func(context.Context, *call, noIn) (any, error) { return app.HarnessRuns() })

	addTool[harnessCompareIn, *harness.Comparison](s, ro("harness_compare", "Compare two saved external benchmark harness runs (bernie bench runs compare)."), nil,
		func(_ context.Context, _ *call, in harnessCompareIn) (any, error) {
			return app.HarnessCompare(in.A, in.B)
		})
}
