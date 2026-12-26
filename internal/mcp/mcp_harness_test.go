package mcp

import (
	"slices"
	"testing"
)

func TestHarnessReadToolsListedAndNotMutating(t *testing.T) {
	isolate(t)
	listed := names(listTools(t, connect(t, Options{})))
	for _, name := range []string{"discover", "harness_tools", "harness_runs", "harness_compare"} {
		if IsMutating(name) {
			t.Errorf("IsMutating(%q) = true, want false", name)
		}
		if !slices.Contains(listed, name) {
			t.Errorf("read-only mode does not list %q", name)
		}
	}
}

func TestHarnessToolsReturnsBuiltIns(t *testing.T) {
	isolate(t)
	cs := connect(t, Options{})
	res := callTool(t, cs, "harness_tools", map[string]any{})
	if res.IsError {
		t.Fatalf("harness_tools: %s", resultText(res))
	}
	rows, ok := res.StructuredContent.([]any)
	if !ok {
		t.Fatalf("harness_tools structured content = %T (%+v), want []any", res.StructuredContent, res.StructuredContent)
	}
	var ids []string
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			if id, ok := m["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	for _, want := range []string{"betterbench", "lil-bench", "specbench", "broodbench", "qualitybench"} {
		if !slices.Contains(ids, want) {
			t.Errorf("harness_tools missing %q in %v", want, ids)
		}
	}
}

func TestHarnessRunsEmptyState(t *testing.T) {
	isolate(t)
	cs := connect(t, Options{})
	res := callTool(t, cs, "harness_runs", map[string]any{})
	if res.IsError {
		t.Fatalf("harness_runs: %s", resultText(res))
	}
	rows, ok := res.StructuredContent.([]any)
	if !ok {
		t.Fatalf("harness_runs structured content = %T (%+v), want []any", res.StructuredContent, res.StructuredContent)
	}
	if len(rows) != 0 {
		t.Fatalf("harness_runs len = %d (%+v), want 0", len(rows), rows)
	}
}
