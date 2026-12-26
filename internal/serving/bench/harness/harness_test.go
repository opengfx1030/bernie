package harness

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestListWithUserOverrideAndCustomTool(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("BERNIE_CONFIG_DIR", cfg)
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ConfigDir(), "custom.yaml"), []byte(`
id: my-bench
name: My Bench
kind: speed
command: ["/bin/echo", "{url}", "{model}"]
output_mode: stdout
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ConfigDir(), "specbench.yaml"), []byte(`
id: specbench
name: Custom SpecBench
kind: spec
command: ["/bin/echo", "{out}"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	oldLook := lookPath
	oldPy := probePythonModule
	t.Cleanup(func() { lookPath, probePythonModule = oldLook, oldPy })
	lookPath = func(bin string) string {
		if bin == "L80" {
			return "/usr/local/bin/L80"
		}
		return ""
	}
	probePythonModule = func(context.Context, string) bool { return false }

	tools := ListTools(context.Background())
	byID := map[string]Tool{}
	for _, tool := range tools {
		byID[tool.ID] = tool
	}
	if !byID["betterbench"].Available || byID["betterbench"].ResolvedBin != "/usr/local/bin/L80" {
		t.Errorf("betterbench = %+v", byID["betterbench"])
	}
	if byID["lil-bench"].Available {
		t.Errorf("lil-bench should be unavailable: %+v", byID["lil-bench"])
	}
	if byID["specbench"].Source != "user" || byID["specbench"].Name != "Custom SpecBench" || !byID["specbench"].Available {
		t.Errorf("specbench override = %+v", byID["specbench"])
	}
	if byID["my-bench"].Source != "user" || !byID["my-bench"].Available {
		t.Errorf("my-bench = %+v", byID["my-bench"])
	}
}

func TestParseResultFormats(t *testing.T) {
	bb := `{"betterbench_version":"0.6.1","single_stream":{"chat":[{"ok":true,"decode_tps":50,"ttft_ms":200},{"ok":true,"decode_tps":60,"ttft_ms":300}]},"concurrency":[{"level":1,"aggregate_tps":55,"decode_tps":[55],"ttft_ms":[250]},{"level":8,"aggregate_tps":240,"decode_tps":[30],"ttft_ms":[400]}],"prefill":[{"target_depth":32768,"pp_tps":[4000],"ttft_ms":[8000]}]}`
	s := ParseResult("", []byte(bb))
	if s == nil || s.Format != "betterbench" || *s.DecodeC1TokS != 55 || *s.PeakAggTokS != 240 || *s.PrefillMaxTokS != 4000 {
		t.Fatalf("betterbench summary = %+v", s)
	}

	lb := `{"schema":"lil-bench-result/1","summary":{"decode":[{"concurrency":1,"context":0,"per_user_tok_s":48,"tok_s":48,"ttft_p50":0.25},{"concurrency":16,"context":131072,"per_user_tok_s":17,"tok_s":269,"ttft_p50":1.2}],"prefill":{"131072":{"prompt_tokens":131071,"tok_per_sec":6262,"ttft_seconds":20.9}}}}`
	s = ParseResult("", []byte(lb))
	if s == nil || s.Format != "lil-bench" || *s.DecodeC1TokS != 48 || *s.PeakAggTokS != 269 || *s.PrefillMaxTokS != 6262 {
		t.Fatalf("lil-bench summary = %+v", s)
	}

	sb := `{"specbench":{"coding":[{"server_decode_tok_s":60,"acceptance_rate":0.5,"ttft_s":0.3},{"server_decode_tok_s":70,"acceptance_rate":0.6,"ttft_s":0.4}]}}`
	s = ParseResult("", []byte(sb))
	if s == nil || s.Format != "specbench" || math.Abs(*s.DecodeC1TokS-65) > 1e-9 || math.Abs(*s.SpecAcceptPct-55) > 1e-9 {
		t.Fatalf("specbench summary = %+v", s)
	}

	br := `{"summary":[{"model":"m","passed":9,"graded":10,"accuracy":0.9}],"cases":[]}`
	s = ParseResult("", []byte(br))
	if s == nil || s.Format != "broodbench" || math.Abs(*s.AccuracyPct-90) > 1e-9 {
		t.Fatalf("broodbench summary = %+v", s)
	}
}

func TestRunListLogsDelete(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	script := filepath.Join(t.TempDir(), "fake.sh")
	body := `#!/bin/sh
echo "running against $1 model $2"
printf '{"specbench":{"coding":[{"server_decode_tok_s":88,"acceptance_rate":0.75,"ttft_s":0.1}]}}\n' > "$3"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := Tool{
		ID: "specbench", Name: "SpecBench", Kind: "spec",
		Command: []string{script, "{url}", "{model}", "{out}"}, OutputMode: "file", Parser: "specbench",
		Available: true, ResolvedCmd: []string{script, "{url}", "{model}", "{out}"}, ResolvedOut: "file",
	}
	rec, err := Run(context.Background(), tool, RunOptions{URL: "http://127.0.0.1:8000", Model: "m1"})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if rec.Status != StatusDone || rec.Summary == nil || *rec.Summary.DecodeC1TokS != 88 {
		t.Fatalf("rec = %+v", rec)
	}
	runs, err := ListRuns()
	if err != nil || len(runs) != 1 || runs[0].ID != rec.ID {
		t.Fatalf("List = %+v, %v", runs, err)
	}
	lines, _, err := Logs(rec.ID[:8], 10)
	if err != nil || len(lines) != 1 || lines[0] != "running against http://127.0.0.1:8000 model m1" {
		t.Fatalf("Logs = %v, %v", lines, err)
	}
	if _, err := Delete(rec.ID); err != nil {
		t.Fatalf("Delete = %v", err)
	}
	if runs, _ := ListRuns(); len(runs) != 0 {
		t.Fatalf("expected empty list after delete, got %+v", runs)
	}
}

func TestQualityBenchDefinition(t *testing.T) {
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())
	oldLook := lookPath
	t.Cleanup(func() { lookPath = oldLook })
	lookPath = func(bin string) string {
		if bin == "L80" {
			return "/usr/local/bin/L80"
		}
		return ""
	}
	tool, err := GetTool(context.Background(), "qualitybench")
	if err != nil {
		t.Fatalf("GetTool(qualitybench): %v", err)
	}
	wantCmd := []string{"L80", "qualitybench", "--endpoint", "{url}", "--model", "{model}", "--out", "{out}", "--no-publish", "--yes"}
	if !slices.Equal(tool.Command, wantCmd) {
		t.Errorf("Command = %v, want %v", tool.Command, wantCmd)
	}
	if !slices.Equal(tool.QuickArgs, []string{"--quick"}) {
		t.Errorf("QuickArgs = %v, want [--quick]", tool.QuickArgs)
	}
	if tool.OutputMode != "file" || tool.Parser != "qualitybench" || !tool.Available {
		t.Errorf("qualitybench = %+v", tool)
	}
}

func TestParseResultQualityBench(t *testing.T) {
	t.Run("object tasks fractions", func(t *testing.T) {
		doc := `{"qualitybench_version":"1.0","tasks":{"mmlu":{"accuracy":0.82,"passed":41,"total":50},"humaneval":{"pass_rate":0.6}}}`
		s := ParseResult("", []byte(doc))
		if s == nil || s.Format != "qualitybench" {
			t.Fatalf("summary = %+v", s)
		}
		if s.AccuracyPct == nil || math.Abs(*s.AccuracyPct-71.0) > 1e-9 {
			t.Fatalf("AccuracyPct = %v, want 71.0", s.AccuracyPct)
		}
		if len(s.Rows) != 2 || s.Rows[0].Group != "task/humaneval" || s.Rows[0].Extra != "60.0%" {
			t.Errorf("row[0] = %+v", s.Rows)
		}
		if s.Rows[1].Group != "task/mmlu" || s.Rows[1].Extra != "41/50 (82.0%)" {
			t.Errorf("row[1] = %+v", s.Rows[1])
		}
		if s.Headline != "71.0% accuracy" {
			t.Errorf("Headline = %q", s.Headline)
		}
	})

	t.Run("array tasks percents and top-level overall_accuracy", func(t *testing.T) {
		doc := `{"overall_accuracy":88.5,"tasks":[{"name":"arc","score":90},{"task":"hellaswag","passed":17,"total":20}]}`
		s := ParseResult("", []byte(doc))
		if s == nil || s.Format != "qualitybench" {
			t.Fatalf("summary = %+v", s)
		}
		if s.AccuracyPct == nil || math.Abs(*s.AccuracyPct-88.5) > 1e-9 {
			t.Fatalf("AccuracyPct = %v, want 88.5", s.AccuracyPct)
		}
		if len(s.Rows) != 2 || s.Rows[0].Group != "task/arc" || s.Rows[0].Extra != "90.0%" {
			t.Errorf("row[0] = %+v", s.Rows)
		}
		if s.Rows[1].Group != "task/hellaswag" || s.Rows[1].Extra != "17/20 (85.0%)" {
			t.Errorf("row[1] = %+v", s.Rows[1])
		}
	})

	t.Run("explicit parser top-level score fraction", func(t *testing.T) {
		doc := `{"score":0.75}`
		s := ParseResult("qualitybench", []byte(doc))
		if s == nil || s.Format != "qualitybench" || s.AccuracyPct == nil || math.Abs(*s.AccuracyPct-75.0) > 1e-9 {
			t.Fatalf("summary = %+v", s)
		}
	})

	t.Run("empty payload falls back to generic", func(t *testing.T) {
		s := ParseResult("qualitybench", []byte(`{"tasks":{}}`))
		if s == nil || s.Format != "generic" {
			t.Fatalf("expected generic fallback, got %+v", s)
		}
	})
}

func TestCompareRuns(t *testing.T) {
	now := time.Now().UTC()
	makeRun := func(id, tool, model string, s *Summary) *RunRecord {
		return &RunRecord{ID: id, Tool: tool, Model: model, StartedAt: now, Summary: s}
	}

	if _, err := CompareRuns(nil, makeRun("b", "t", "m", &Summary{})); err == nil {
		t.Fatal("expected error for nil base run")
	}
	if _, err := CompareRuns(makeRun("a", "t", "m", nil), makeRun("b", "t", "m", &Summary{})); err == nil {
		t.Fatal("expected error for nil base summary")
	}
	if _, err := CompareRuns(makeRun("a", "t", "m", &Summary{}), makeRun("b", "t", "m", nil)); err == nil {
		t.Fatal("expected error for nil cand summary")
	}

	a := makeRun("r1", "betterbench", "model-a", &Summary{
		Headline:       "100.0 tok/s c=1",
		DecodeC1TokS:   fptr(100.0),
		PeakAggTokS:    fptr(100.0),
		PrefillMaxTokS: fptr(1000.0),
		TTFTP50MS:      fptr(200.0),
		SpecAcceptPct:  fptr(50.0),
		Rows: []MetricRow{
			{Group: "decode/chat", DecodeTokS: fptr(100.0), TTFTMS: fptr(200.0)},
			{Group: "decode/code", DecodeTokS: fptr(80.0)},
		},
	})
	b := makeRun("r2", "betterbench", "model-a", &Summary{
		Headline:       "102.0 tok/s c=1",
		DecodeC1TokS:   fptr(102.0),  // +2.0% exact boundary -> better
		PeakAggTokS:    fptr(101.99), // +1.99% inside noise band -> same
		PrefillMaxTokS: fptr(980.0),  // -2.0% exact boundary -> worse
		TTFTP50MS:      fptr(190.0),  // -5.0% lower is better -> better
		AccuracyPct:    fptr(85.0),   // missing in base -> na
		Rows: []MetricRow{
			{Group: "decode/code", DecodeTokS: fptr(80.0)},
			{Group: "decode/math", DecodeTokS: fptr(90.0)},
			{Group: "decode/chat", DecodeTokS: fptr(110.0), TTFTMS: fptr(220.0)}, // +10% TTFT -> worse
		},
	})

	cmp, err := CompareRuns(a, b)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}
	if !cmp.SameTool || len(cmp.Warnings) != 0 {
		t.Errorf("SameTool=%v Warnings=%v", cmp.SameTool, cmp.Warnings)
	}
	byKey := map[string]MetricDelta{}
	for _, h := range cmp.Headlines {
		byKey[h.Metric] = h
	}
	wantVerdict := map[string]string{
		"decode_c1_tok_s":   "better",
		"peak_agg_tok_s":    "same",
		"prefill_max_tok_s": "worse",
		"ttft_p50_ms":       "better",
		"spec_accept_pct":   "na",
		"accuracy_pct":      "na",
	}
	for k, want := range wantVerdict {
		got, ok := byKey[k]
		if !ok {
			t.Errorf("missing headline %q", k)
			continue
		}
		if got.Verdict != want {
			t.Errorf("headline %s verdict = %q, want %q (pct=%v)", k, got.Verdict, want, got.PctChange)
		}
	}
	// Deterministic row order: a's order then unseen from b.
	wantOrder := []string{"decode/chat", "decode/code", "decode/math"}
	if len(cmp.Rows) != len(wantOrder) {
		t.Fatalf("rows len = %d, want %d", len(cmp.Rows), len(wantOrder))
	}
	for i, w := range wantOrder {
		if cmp.Rows[i].Group != w {
			t.Errorf("row[%d].Group = %q, want %q", i, cmp.Rows[i].Group, w)
		}
	}
	if cmp.Rows[0].TTFT == nil || cmp.Rows[0].TTFT.Verdict != "worse" {
		t.Errorf("chat TTFT = %+v, want worse", cmp.Rows[0].TTFT)
	}
	if cmp.Rows[2].Decode == nil || cmp.Rows[2].Decode.Verdict != "na" {
		t.Errorf("math Decode = %+v, want na", cmp.Rows[2].Decode)
	}

	// Cross-tool and cross-model warnings.
	c := makeRun("r3", "lil-bench", "model-b", &Summary{DecodeC1TokS: fptr(0.0)})
	d := makeRun("r4", "specbench", "model-c", &Summary{DecodeC1TokS: fptr(10.0)})
	wcmp, err := CompareRuns(c, d)
	if err != nil {
		t.Fatalf("CompareRuns cross: %v", err)
	}
	if wcmp.SameTool || len(wcmp.Warnings) != 2 {
		t.Errorf("SameTool=%v Warnings=%v, want false and 2 warnings", wcmp.SameTool, wcmp.Warnings)
	}
	if wcmp.Headlines[0].Verdict != "better" || wcmp.Headlines[0].PctChange != nil {
		t.Errorf("zero base delta = %+v, want better with nil pct_change", wcmp.Headlines[0])
	}
}
