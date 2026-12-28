package benchcmd

import (
	"strings"
	"testing"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/bench/suite"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

func TestFingerprintLineShowsGPUScope(t *testing.T) {
	line := fingerprintLine(map[string]string{
		"host":      "gpu-box",
		"gpus":      "1x AMD Radeon PRO V620 (gfx1030)",
		"gpu_scope": "run",
		"run":       "flash",
	})
	for _, want := range []string{"host gpu-box", "gpus 1x AMD Radeon PRO V620 (gfx1030) (run)", "run flash"} {
		if !strings.Contains(line, want) {
			t.Errorf("fingerprint line %q lacks %q", line, want)
		}
	}
}

// testCell is a cell with the five groups of numbers of spec §10.
func testCell() *bench.Cell {
	return &bench.Cell{
		Concurrency: 1, NumPrompts: 4, Completed: 4, Failed: 0,
		Measurement: bench.Measurement{
			DurationS:      3.21,
			TokensPerChunk: 1, MeanPromptTokens: 512, MeanOutputTokens: 64, OutputTokS: 48.2,
			Prefill: &bench.Rate{AggTokS: 1234.5, WindowS: 1.6,
				Req: &bench.Dist{Mean: 900.1, P50: 890, P95: 950.2, Min: 800, Max: 950.2}},
			Decode: &bench.Rate{AggTokS: 45.6, WindowS: 2,
				Req: &bench.Dist{Mean: 44.9, P50: 44.5, P95: 46, Min: 43, Max: 46}},
			TTFTs: &bench.Dist{Mean: 0.512, P50: 0.5, P95: 0.56, Min: 0.49, Max: 0.56},
			ITLms: &bench.Dist{Mean: 21.4, P50: 21, P95: 24, Min: 20, Max: 24},
		},
	}
}

// TestPrintCellTable checks the table of a cell: the five groups, their
// units and the numbers of the result.
func TestPrintCellTable(t *testing.T) {
	var b strings.Builder
	printCell(&b, testCell())
	want := `cell c=1   4 ok / 0 failed   wall 3.21 s   1.00 tok/chunk   in/out 512/64 tok
metric                agg  req mean   req p50   req p95   req min   req max
prefill tok/s      1234.5     900.1     890.0     950.2     800.0     950.2
decode tok/s         45.6      44.9      44.5      46.0      43.0      46.0
TTFT s                  –     0.512     0.500     0.560     0.490     0.560
ITL ms                  –     21.40     21.00     24.00     20.00     24.00
output tok/s         48.2         –         –         –         –         –
`
	if b.String() != want {
		t.Errorf("the cell table is:\n%s\nwant:\n%s", b.String(), want)
	}
}

// TestPrintCellTableWithoutNumbers checks that a cell without measured
// numbers shows a dash and not a zero.
func TestPrintCellTableWithoutNumbers(t *testing.T) {
	var b strings.Builder
	printCell(&b, &bench.Cell{Concurrency: 1, NumPrompts: 2, Completed: 0, Failed: 2, Measurement: bench.Measurement{DurationS: 1}})
	lines := strings.Split(b.String(), "\n")
	if len(lines) < 3 {
		t.Fatalf("the cell table is short:\n%s", b.String())
	}
	// The rows of the table hold no number: a cell that measured nothing
	// shows a dash everywhere.
	for _, line := range lines[2:] {
		if strings.ContainsAny(line, "0123456789") {
			t.Errorf("the cell table shows a zero instead of a dash:\n%s", b.String())
		}
	}
	if !strings.Contains(b.String(), "TTFT s") || !strings.Contains(b.String(), "–") {
		t.Errorf("the cell table lacks the units or the dash:\n%s", b.String())
	}
}

// TestPrintReceiptIsMarkdown checks that the receipt holds the scope of the
// two runs, their correctness, the numbers, the verdict and the command
// that reproduces it: it is the text of a pull request.
func TestPrintReceiptIsMarkdown(t *testing.T) {
	fp := map[string]string{"host": "gpu-box", "gpus": "1x AMD Radeon PRO V620 (gfx1030)", "gpu_scope": "run", "recipe": "flash"}
	base := &bench.Result{ID: "20260101T000000Z-aaaaaa", Model: "m", URL: "http://127.0.0.1:8000",
		Fingerprint: fp, Cells: []bench.Cell{{Concurrency: 1, Group: "1k",
			Measurement: bench.Measurement{Recall: &bench.Recall{Asked: 4, Passed: 4}}}}}
	cand := &bench.Result{ID: "20260101T010000Z-bbbbbb", Model: "m", URL: "http://127.0.0.1:8000",
		Fingerprint: fp, Cells: []bench.Cell{{Concurrency: 1, Group: "1k",
			Measurement: bench.Measurement{Recall: &bench.Recall{Asked: 4, Passed: 4}}}}}
	v := &suite.Verdict{
		Workload: bench.Workload{SuiteID: "pr", SuiteDigest: "abcdef0123456789"},
		A:        base, B: cand,
		Cells: []suite.CellVerdict{{Group: "1k", Concurrency: 1, Metrics: []suite.MetricVerdict{
			{Metric: "prefill.agg_tok_s", Label: "prefill tok/s", Base: 100, Cand: 99, DeltaPct: -1, Verdict: "same"},
		}}},
		Summary: suite.Summary{Same: 1, RecallOK: true},
		Valid:   true,
	}
	out := suite.Receipt(v)
	for _, want := range []string{
		"# Benchmark receipt",
		"## Scope",
		"| baseline | 20260101T000000Z-aaaaaa |",
		"| candidate | 20260101T010000Z-bbbbbb |",
		"| suite | pr (digest abcdef012345) |",
		"## Correctness",
		"| 1k c=1 | 4/4 passed | – | 0 | 0 | no |",
		"## Timings",
		"| prefill tok/s | 100.0 | 99.0 | -1.0 % | same |",
		"## Verdict",
		"0 better, 1 same, 0 worse, 0 noisy; recall ok.",
		"## Reproduce",
		"bernie bench compare 20260101T000000Z-aaaaaa 20260101T010000Z-bbbbbb --markdown",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the receipt lacks %q:\n%s", want, out)
		}
	}
}

// TestPrintResultExplainsTheMetrics checks that the text says how the
// prefill and the decode numbers are measured.
func TestPrintResultExplainsTheMetrics(t *testing.T) {
	var b strings.Builder
	printBenchResult(&b, &bench.Result{ID: "x", Model: "m", URL: "http://127.0.0.1:8000",
		Cells: []bench.Cell{*testCell()}})
	for _, want := range []string{"prefill per request", "decode per request", "prompt tokens", "time to first token"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the result lacks %q:\n%s", want, b.String())
		}
	}
}

func TestParseQualifyTiers(t *testing.T) {
	tiers, err := parseQualifyTiers("16K,64K,128K,200K,262K,4096")
	if err != nil {
		t.Fatalf("parseQualifyTiers: %v", err)
	}
	want := []qualify.TierSpec{
		{Name: "16K", PromptTokens: 16384},
		{Name: "64K", PromptTokens: 65536},
		{Name: "128K", PromptTokens: 131072},
		{Name: "200K", PromptTokens: 204800},
		{Name: "262K", PromptTokens: 262144},
		{Name: "4K", PromptTokens: 4096},
	}
	if len(tiers) != len(want) {
		t.Fatalf("got %d tiers, want %d: %+v", len(tiers), len(want), tiers)
	}
	for i := range want {
		if tiers[i] != want[i] {
			t.Errorf("tier %d: got %+v, want %+v", i, tiers[i], want[i])
		}
	}
	for _, bad := range []string{"", "0", "-4K", "abc", "64K,"} {
		if _, err := parseQualifyTiers(bad); err == nil {
			t.Errorf("parseQualifyTiers(%q): expected error", bad)
		}
	}
}

func TestRenderReceiptYAMLAndPrintQualify(t *testing.T) {
	rc := recipe.Receipt{
		Date:  "2026-12-28",
		Stage: "B",
		Mode:  "docker",
		ColdPrefill: []recipe.ColdPrefillPoint{
			{Tier: "200K", PromptTok: 204800, EffPFTokS: 812.5, TTFTS: 252.1, Needle: "pass"},
		},
		DecodeC1: &recipe.DecodeC1Spec{
			Math512: &recipe.DecodeCell{DecTokS: 39.8, TTFTMS: 88.0, ITLP50MS: 25.1},
			Code512: &recipe.DecodeCell{DecTokS: 41.2, TTFTMS: 95.0, ITLP50MS: 24.3},
		},
	}
	b, err := renderReceiptYAML(rc)
	if err != nil {
		t.Fatalf("renderReceiptYAML: %v", err)
	}
	y := string(b)
	for _, want := range []string{"receipts:", "stage: B", "cold_prefill:", "eff_pf_tok_s: 812.5", "decode_c1:"} {
		if !strings.Contains(y, want) {
			t.Errorf("YAML missing %q:\n%s", want, y)
		}
	}

	var out strings.Builder
	printQualifyResult(&out, &qualify.Result{
		ID:       "q-1",
		Stage:    "B",
		Pass:     true,
		Model:    "m",
		URL:      "http://127.0.0.1:8000",
		RecipeID: "demo",
		Receipt:  rc,
		Regression: &qualify.RegressionReport{
			RecipeID: "demo",
			Status:   "ok",
			Items:    []qualify.RegressionItem{{Metric: "decode_c1", Expected: 40, Actual: 41.2, DeltaPct: 3.0, Status: "ok"}},
		},
	})
	for _, want := range []string{"q-1", "stage B", "PASS", "200K", "needle pass", "decode c=1 (math512): 39.8 tok/s", "decode c=1 (code512): 41.2 tok/s", "vs recipe demo: ok (decode_c1 41.2 vs 40.0 (+3.0%))"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("printQualifyResult missing %q:\n%s", want, out.String())
		}
	}

	var listOut strings.Builder
	printQualifyList(&listOut, nil)
	if !strings.Contains(listOut.String(), "no qualification results") {
		t.Errorf("empty printQualifyList: %q", listOut.String())
	}
}
