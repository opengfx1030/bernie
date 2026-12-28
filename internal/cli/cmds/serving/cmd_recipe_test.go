package serving

import (
	"strings"
	"testing"
	"time"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/qualify"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/serving/runner"
)

func TestPrintPlanShowsSettingReasons(t *testing.T) {
	p := &recipe.Plan{
		Recipe: "demo", Name: "demo", Mode: recipe.ModeHost, Entrypoint: "cli",
		Variant: "fast", EngineCommit: "deadbeef", ImageDigest: "sha256:abc",
		Model: "org/model", Port: 8000, Env: map[string]string{"MODE": "fast"},
		Args: []string{"org/model"}, Settings: []recipe.Setting{
			{Setting: "env.MODE", Value: "fast", Why: "Selects the fast path."},
		},
		Exec: &recipe.Exec{Argv: []string{"vllm", "serve", "org/model"}},
	}
	var out strings.Builder
	printPlan(&out, p)
	got := out.String()
	for _, want := range []string{
		"# variant:   fast\n",
		"# commit:    deadbeef\n",
		"# env.MODE=fast\n#   why: Selects the fast path.\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plan missing %q:\n%s", want, got)
		}
	}
}

func TestPrintRecipeListAndSyncV2(t *testing.T) {
	var listOut strings.Builder
	printRecipeList(&listOut, recipe.Listing{
		Recipes: []recipe.ListEntry{{
			ID: "qwen", Status: "validated", GPUs: 2, Arch: []string{"gfx1030"},
			Modes: []string{"container"}, Model: "org/qwen",
			ContextTier: "200K",
			Perf:        &recipe.PerfHeadline{DecodeC1TokS: 42.5, PeakAggTokS: 160, PrefillTokS: 1100},
			Fit:         recipe.Fit{Status: recipe.FitYes},
		}},
	}, true)
	gotList := listOut.String()
	for _, want := range []string{"TIER", "PERF", "200K", "c1:42.5", "agg:160", "pf:1100"} {
		if !strings.Contains(gotList, want) {
			t.Errorf("recipe list missing %q:\n%s", want, gotList)
		}
	}

	var syncOut strings.Builder
	printRecipeSync(&syncOut, recipe.SyncStatus{
		Source: "https://example/bundle.tar.gz", NotModified: true, RecipeCount: 3,
	})
	if !strings.Contains(syncOut.String(), "(up to date)") {
		t.Errorf("sync output missing (up to date):\n%s", syncOut.String())
	}
}

func TestRecipeFromRunScrubsEnvAndBenchReceipt(t *testing.T) {
	rec := &runner.Record{
		Name: "run1", Recipe: "qwen", Mode: recipe.ModeContainer, ServerEngine: "vllm",
		Plan: &recipe.Plan{
			Engine: "vllm", Model: "org/qwen", Host: "127.0.0.1", Port: 18080,
			GPUs:  []int{0, 1},
			Args:  []string{"org/qwen", "--tensor-parallel-size", "2", "--max-model-len", "131072", "--enable-prefix-caching", "--api-key", "secret123", "--hf-token=hf_secret"},
			Image: "ghcr.io/org/vllm:1", ImageDigest: "sha256:abc",
			EngineCommit: "deadbeef",
			Env: map[string]string{
				"HF_TOKEN":        "secret",
				"MY_API_KEY":      "secret",
				"HSA_ENABLE_SDMA": "0",
			},
		},
	}
	r := recipeFromRun(rec)
	if r.Schema != 2 || r.Engine != "vllm" || r.Requires.GPUs != 2 || r.Model.MaxSeqLen != 131072 {
		t.Fatalf("unexpected recipeFromRun: %+v", r.Spec)
	}
	if r.Args["host"] != "127.0.0.1" || r.Args["port"] != 18080 || r.Args["tensor-parallel-size"] != 2 || r.Args["enable-prefix-caching"] != true {
		t.Errorf("unexpected reconstructed args: %+v", r.Args)
	}
	if _, leaked := r.Args["api-key"]; leaked {
		t.Errorf("api-key flag was not scrubbed")
	}
	if _, leaked := r.Args["hf-token"]; leaked {
		t.Errorf("hf-token flag was not scrubbed")
	}
	if _, leaked := r.Env["HF_TOKEN"]; leaked {
		t.Errorf("HF_TOKEN was not scrubbed")
	}
	if _, leaked := r.Env["MY_API_KEY"]; leaked {
		t.Errorf("MY_API_KEY was not scrubbed")
	}
	if r.Env["HSA_ENABLE_SDMA"] != "0" {
		t.Errorf("non-secret env missing: %+v", r.Env)
	}

	hixRec := &runner.Record{Name: "h1", ServerEngine: "hix2"}
	if hr := recipeFromRun(hixRec); hr.Requires.ROCmMin != "" {
		t.Errorf("hix2 recipe should omit ROCmMin, got %q", hr.Requires.ROCmMin)
	}

	rc := receiptFromBench(&bench.Result{
		Time: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		Cells: []bench.Cell{
			{Concurrency: 1, InputLen: 65536, Completed: 2, Measurement: bench.Measurement{DecodeTokS: 30, PrefillTokS: 900, TTFTP50: 110}},
			{Concurrency: 4, InputLen: 4096, OutputLen: 512, Completed: 4, Measurement: bench.Measurement{OutputTokS: 120, DecodeTokS: 28}},
		},
	}, rec)
	if rc.Stage != "partial" || rc.Mode != "docker" || rc.Envelope == nil || rc.Envelope.GPUs != 2 {
		t.Fatalf("unexpected receipt header: %+v", rc)
	}
	if len(rc.ColdPrefill) != 1 || rc.ColdPrefill[0].Tier != "64K" || rc.ColdPrefill[0].PromptTok != 65536 || rc.ColdPrefill[0].EffPFTokS != 900 || rc.ColdPrefill[0].TTFTS != 0.11 {
		t.Errorf("unexpected cold_prefill: %+v", rc.ColdPrefill)
	}
	if rc.DecodeC1 == nil || rc.DecodeC1.Code512.DecTokS != 30 || rc.DecodeC1.Code512.TTFTMS != 110 {
		t.Errorf("unexpected decode_c1: %+v", rc.DecodeC1)
	}
	if len(rc.Concurrent) != 1 || rc.Concurrent[0].C != 4 || rc.Concurrent[0].PromptCtx != 4096 || rc.Concurrent[0].AggTokS != 120 {
		t.Errorf("unexpected concurrent: %+v", rc.Concurrent)
	}
}

func TestApplyQualifyReceiptStatusPromotion(t *testing.T) {
	zero := 0
	yes := true
	ref := &recipe.Recipe{ID: "demo", Spec: recipe.Spec{Schema: 2, Status: "reference", Model: recipe.Model{MaxSeqLen: 204800}}}

	// Failed Stage A does not promote reference.
	applyQualifyReceipt(ref, &qualify.Result{Stage: "A", Pass: false, Receipt: recipe.Receipt{Stage: "A"}})
	if ref.Status != "reference" {
		t.Errorf("stage A fail on reference: got status %q, want reference", ref.Status)
	}

	// Passing Stage A promotes reference -> experimental.
	applyQualifyReceipt(ref, &qualify.Result{Stage: "A", Pass: true, Receipt: recipe.Receipt{Stage: "A"}})
	if ref.Status != "experimental" {
		t.Errorf("stage A pass on reference: got status %q, want experimental", ref.Status)
	}

	// Incomplete Stage B receipt does not promote to validated even if Pass is true.
	applyQualifyReceipt(ref, &qualify.Result{Stage: "B", Pass: true, Receipt: recipe.Receipt{Stage: "B"}})
	if ref.Status != "experimental" {
		t.Errorf("incomplete stage B receipt should not validate: got status %q", ref.Status)
	}

	// Failing Stage B does not validate.
	validStageB := recipe.Receipt{
		Stage:        "B",
		Mode:         "bare",
		EngineCommit: "deadbeef",
		Envelope:     &recipe.ReceiptEnvelope{MaxSeqLen: 204800, MaxSeqs: 4, PowerCapW: 175},
		Gates: &recipe.ReceiptGates{
			KFDEvictedMSDelta: &zero,
			ZeroNaNs:          &yes,
			NeedleAllPass:     &yes,
			CachedTokensCold:  &zero,
		},
		ColdPrefill: []recipe.ColdPrefillPoint{{Tier: "200K", PromptTok: 204800, EffPFTokS: 800, Needle: "pass"}},
		DecodeC1: &recipe.DecodeC1Spec{
			Math512: &recipe.DecodeCell{DecTokS: 40},
			Code512: &recipe.DecodeCell{DecTokS: 42},
		},
		Concurrent: []recipe.ConcurrentPoint{{C: 4, AggTokS: 120}},
		Mixed:      &recipe.MixedGuard{Stalls250ms: &zero},
	}
	applyQualifyReceipt(ref, &qualify.Result{Stage: "B", Pass: false, Receipt: validStageB})
	if ref.Status != "experimental" {
		t.Errorf("stage B fail should not validate: got status %q", ref.Status)
	}

	// Passing, valid Stage B receipt promotes to validated.
	applyQualifyReceipt(ref, &qualify.Result{Stage: "B", Pass: true, Receipt: validStageB})
	if ref.Status != "validated" {
		t.Errorf("valid stage B pass: got status %q, want validated", ref.Status)
	}
	if len(ref.Receipts) != 5 {
		t.Errorf("expected 5 receipts, got %d", len(ref.Receipts))
	}
}
