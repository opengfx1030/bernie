package harness

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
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
