package recipe

import (
	"strings"
	"testing"
)

func TestValidateV2ReceiptsAndPerfHeadline(t *testing.T) {
	zero, yes, no := 0, true, false
	badKFD := 5
	stalls := 0
	digest := "sha256:" + strings.Repeat("a", 64)

	valid := &Recipe{
		ID: "rec-ok",
		Spec: Spec{
			Schema:   2,
			Name:     "Validated",
			Status:   "validated",
			Engine:   "vllm",
			Model:    Model{Source: "org/m", MaxSeqLen: 204800},
			Requires: Requires{Arch: []string{"metal", "cpu"}, GPUs: 1},
			Receipts: []Receipt{
				{
					Stage: "partial", Mode: "bare",
					Envelope: &ReceiptEnvelope{PowerCapW: 150},
					Gates:    &ReceiptGates{KFDEvictedMSDelta: &zero, ZeroNaNs: &yes},
					DecodeC1: &DecodeC1Spec{
						Math512: &DecodeCell{DecTokS: 10},
					},
				},
				{
					Stage: "B", Mode: "docker",
					EngineCommit: "abc123", ImageDigest: digest,
					Envelope: &ReceiptEnvelope{
						GPU: "W7800", PowerCapW: 250, MaxSeqs: 4,
						ResidentVRAMGiBPerGPU: 30.5, OffloadVRAMMiB: 128,
						ActualPowerWPerGPU: 240.5,
					},
					Gates: &ReceiptGates{
						KFDEvictedMSDelta: &zero, ZeroNaNs: &yes,
						NeedleAllPass: &yes, CachedTokensCold: &zero,
					},
					ColdPrefill: []ColdPrefillPoint{
						{Tier: "64K", PromptTok: 65536, EffPFTokS: 2000, TTFTS: 32.1, Needle: "pass"},
						{Tier: "200K", PromptTok: 204800, EffPFTokS: 1200, Needle: "pass"},
					},
					DecodeC1: &DecodeC1Spec{
						Math512: &DecodeCell{DecTokS: 40, TTFTMS: 12, ITLP99MS: 28},
						Code512: &DecodeCell{DecTokS: 50},
						Spec:    &SpecDecodeStats{AcceptRate: 0.7, TokPerStep: 2.1},
					},
					Concurrent: []ConcurrentPoint{{C: 4, PromptCtx: 4096, AggTokS: 180, ITLP95MS: 30, ITLMaxMS: 55}},
					Mixed:      &MixedGuard{DuringPFITLP95MS: 120, Stalls250ms: &stalls, Stalls500MS: &stalls},
					WarmPrefix: map[string]any{"hit_rate": 0.9},
					Quality:    map[string]any{"mmlu": 0.8},
				},
			},
		},
	}
	if errs := Validate(valid); len(errs) > 0 {
		t.Fatalf("expected valid schema 2 recipe, got %v", errs)
	}
	// First Stage B receipt, math512 rate, cold_prefill[0], resident_vram_gib_per_gpu.
	h := ExtractPerfHeadline(valid.Receipts)
	if h == nil || h.Stage != "B" || h.DecodeC1TokS != 40 || h.PeakAggTokS != 180 || h.PrefillTokS != 2000 || h.VRAMPerGPUGiB != 30.5 || h.ReceiptCount != 2 || h.HostGPU != "W7800" {
		t.Fatalf("unexpected PerfHeadline: %+v", h)
	}

	// Validated with 0 receipts must fail.
	noReceipts := *valid
	noReceipts.Receipts = nil
	if errs := Validate(&noReceipts); len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), "stage \"B\"") {
		t.Errorf("expected validated without receipts to fail, got %v", errs)
	}

	// Experimental with max_seq_len < 65536 must fail.
	shortExp := *valid
	shortExp.Status = "experimental"
	shortExp.Model.MaxSeqLen = 32768
	shortExp.Receipts = nil
	if errs := Validate(&shortExp); !strings.Contains(strings.Join(errs, "\n"), "65536") {
		t.Errorf("expected experimental <64K error, got %v", errs)
	}

	// Failing gates, invalid stage, and docker digest check.
	invalid := *valid
	invalid.Model.MaxSeqLen = 65536
	invalid.Receipts = []Receipt{
		{
			Stage: "A", Mode: "docker", ImageDigest: "bad",
			Gates: &ReceiptGates{KFDEvictedMSDelta: &badKFD, ZeroNaNs: &no},
		},
		{
			Stage: "B", Mode: "docker",
			Envelope: &ReceiptEnvelope{MaxSeqLen: 65536, MaxSeqs: 2},
			Gates:    &ReceiptGates{KFDEvictedMSDelta: &badKFD, ZeroNaNs: &no, NeedleAllPass: &no},
		},
	}
	errs := Validate(&invalid)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{"stage:", "power_cap_w", "kfd_evicted_ms_delta", "zero_nans", "image_digest", "max_seqs", "max_seq_len", "engine_commit", "needle_all_pass", "cached_tokens_cold", "cold_prefill", "decode_c1", "concurrent", "stalls_250ms"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing expected error containing %q in:\n%s", want, joined)
		}
	}

	// Partial receipt accepts missing Stage B-only gates and allows unknown-field-free v2 fields.
	partial := *valid
	partial.Status = "experimental"
	partial.Receipts = []Receipt{{
		Date: "2026-12-27", Stage: "partial", Mode: "bare",
		Envelope:   &ReceiptEnvelope{PowerCapW: 175, ActualPowerWPerGPU: []float64{160, 162}},
		WarmPrefix: map[string]any{"ok": true},
		Quality:    map[string]any{"ok": true},
	}}
	if errs := Validate(&partial); len(errs) > 0 {
		t.Errorf("partial receipt should validate: %v", errs)
	}

	// Verify JSON decode accepts all new receipt fields under DisallowUnknownFields.
	fullYAML := []byte(`
schema: 2
id: full-fields
name: Full Fields
status: experimental
engine: {name: vllm-rdna}
model: {source: m, max_seq_len: 131072}
hardware: {arch: [gfx1030], gpus: 1}
receipts:
  - date: "2026-12-27"
    stage: "partial"
    mode: bare
    envelope:
      power_cap_w: 175
      actual_power_w_per_gpu: 168.5
      resident_vram_gib_per_gpu: 29.4
      offload_vram_mib: 512
    cold_prefill:
      - {tier: "128K", prompt_tok: 131072, eff_pf_tok_s: 1500, ttft_s: 87.3, needle: pass}
    decode_c1:
      math512: {dec_tok_s: 50, ttft_ms: 20, itl_p99_ms: 40}
      spec: {accept_rate: 0.6, tok_per_step: 1.8}
    concurrent:
      - {c: 4, prompt_ctx: 4096, agg_tok_s: 120, itl_p95_ms: 35, itl_max_ms: 60}
    mixed:
      during_pf_itl_p95_ms: 150
      stalls_250ms: 0
      stalls_500ms: 0
    warm_prefix: {cached_tok: 1024}
    quality: {score: 0.9}
`)
	parsed, err := Parse("full-fields.recipe.yaml", fullYAML)
	if err != nil {
		t.Fatalf("Parse full v2 receipt fields failed: %v", err)
	}
	if errs := Validate(parsed); len(errs) > 0 {
		t.Fatalf("Validate full v2 receipt fields failed: %v", errs)
	}

	// llama-cpp normalizes to llama.cpp.
	llamacpp, err := Parse("lc.recipe.yaml", []byte("schema: 2\nname: LC\nstatus: experimental\nengine: {name: llama-cpp}\nmodel: {source: m}\nhardware: {arch: [metal], gpus: 1}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if llamacpp.Engine != "llama.cpp" {
		t.Errorf("Engine = %q, want llama.cpp", llamacpp.Engine)
	}
	if errs := Validate(llamacpp); len(errs) > 0 {
		t.Errorf("metal llama-cpp should validate: %v", errs)
	}
}
