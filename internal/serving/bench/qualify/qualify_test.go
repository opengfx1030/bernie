package qualify

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
	"github.com/opengfx1030/bernie/internal/serving/vllm/vllmtest"
	"github.com/opengfx1030/bernie/internal/support/fixture"
	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

func TestLoopbackGuard(t *testing.T) {
	_, err := Run(context.Background(), Options{URL: "http://example.com:8000", Quick: true}, nil)
	if err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback refusal, got %v", err)
	}
}

func TestQuickRunAgainstVLLMTest(t *testing.T) {
	t.Setenv(hostroot.EnvVar, t.TempDir())
	srv := httptest.NewServer(vllmtest.New(vllmtest.Config{
		Model:      "test-model",
		RecallMode: "correct",
		ChunkDelay: time.Millisecond,
	}))
	defer srv.Close()

	res, err := Run(context.Background(), Options{
		URL:   srv.URL,
		Quick: true,
		Tiers: []TierSpec{{Name: "1K", PromptTokens: 1024}},
		Seed:  7,
	}, nil)
	if err != nil {
		t.Fatalf("Run quick: %v", err)
	}
	if res.Stage != "partial" {
		t.Errorf("Stage = %q, want partial", res.Stage)
	}
	if !res.Pass {
		t.Errorf("expected quick run to pass, gate failures: %v", res.GateFailures)
	}
	if res.Receipt.Gates == nil || res.Receipt.Gates.KFDEvictedMSDelta != nil {
		t.Errorf("expected nil KFDEvictedMSDelta without KFD proc dir, got %+v", res.Receipt.Gates)
	}
	if res.Receipt.Gates.CleanFlags != nil {
		t.Errorf("expected nil CleanFlags when not measured, got %+v", *res.Receipt.Gates.CleanFlags)
	}
	if len(res.Receipt.ColdPrefill) != 1 || res.Receipt.ColdPrefill[0].Needle != "pass" {
		t.Errorf("unexpected cold_prefill: %+v", res.Receipt.ColdPrefill)
	}
	if res.Receipt.DecodeC1 == nil || res.Receipt.DecodeC1.Math512 == nil || res.Receipt.DecodeC1.Code512 == nil {
		t.Errorf("missing decode_c1 cells: %+v", res.Receipt.DecodeC1)
	}
	if len(res.Receipt.Concurrent) != 1 || res.Receipt.Concurrent[0].C != 4 {
		t.Errorf("unexpected concurrent: %+v", res.Receipt.Concurrent)
	}
	if res.Receipt.Mixed == nil || res.Receipt.Mixed.Stalls250ms == nil {
		t.Errorf("unexpected mixed: %+v", res.Receipt.Mixed)
	}
}

func TestStageBFailsOnKFDEviction(t *testing.T) {
	root := t.TempDir()
	fixture.Write(t, root, map[string]string{
		"sys/class/kfd/kfd/proc/42/stats_0/evicted_ms": "0\n",
	})
	t.Setenv(hostroot.EnvVar, root)

	var bumped atomic.Bool
	fake := vllmtest.New(vllmtest.Config{
		Model:      "test-model",
		RecallMode: "correct",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/completions" && bumped.CompareAndSwap(false, true) {
			fixture.Write(t, root, map[string]string{
				"sys/class/kfd/kfd/proc/42/stats_0/evicted_ms": "15\n",
			})
		}
		fake.ServeHTTP(w, r)
	}))
	defer srv.Close()

	res, err := Run(context.Background(), Options{
		URL:          srv.URL,
		EngineCommit: "abc123",
		MaxSeqLen:    204800,
		Tiers:        []TierSpec{{Name: "200K", PromptTokens: 1024}},
	}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Pass {
		t.Fatalf("expected Stage B failure on KFD eviction, got pass")
	}
	if res.Receipt.Gates == nil || res.Receipt.Gates.KFDEvictedMSDelta == nil || *res.Receipt.Gates.KFDEvictedMSDelta != 15 {
		t.Fatalf("expected kfd_evicted_ms_delta=15, got %+v", res.Receipt.Gates)
	}
	if !strings.Contains(strings.Join(res.GateFailures, "\n"), "kfd_evicted_ms_delta") {
		t.Errorf("expected kfd_evicted_ms_delta failure in %v", res.GateFailures)
	}
	joined := strings.Join(res.GateFailures, "\n")
	if !strings.Contains(joined, "power_cap_w") {
		t.Errorf("expected power_cap_w failure in %v", res.GateFailures)
	}
	if !strings.Contains(joined, "cold_prefill") {
		t.Errorf("expected cold_prefill failure for 1024-tok 200K label in %v", res.GateFailures)
	}
}

func TestStageBChecksPowerCapAndActualPromptLen(t *testing.T) {
	zero, yes := 0, true
	stalls := 0
	rc := recipe.Receipt{
		Stage: "B", Mode: "bare", EngineCommit: "abc123",
		Envelope: &recipe.ReceiptEnvelope{MaxSeqLen: 204800, MaxSeqs: 4},
		Gates: &recipe.ReceiptGates{
			KFDEvictedMSDelta: &zero, ZeroNaNs: &yes,
			NeedleAllPass: &yes, CachedTokensCold: &zero,
		},
		ColdPrefill: []recipe.ColdPrefillPoint{{Tier: "200K", PromptTok: 1024, EffPFTokS: 500, Needle: "pass"}},
		DecodeC1:    &recipe.DecodeC1Spec{Math512: &recipe.DecodeCell{DecTokS: 20}, Code512: &recipe.DecodeCell{DecTokS: 20}},
		Concurrent:  []recipe.ConcurrentPoint{{C: 4, AggTokS: 80}},
		Mixed:       &recipe.MixedGuard{Stalls250ms: &stalls},
	}
	errs := strings.Join(recipe.ValidateReceiptForStageB(rc, 204800), "\n")
	if !strings.Contains(errs, "power_cap_w") {
		t.Errorf("expected power_cap_w error, got %s", errs)
	}
	if !strings.Contains(errs, "cold_prefill") {
		t.Errorf("expected cold_prefill error for short 200K point, got %s", errs)
	}
	rc.Envelope.PowerCapW = 200
	rc.ColdPrefill[0].PromptTok = 0
	if got := recipe.ValidateReceiptForStageB(rc, 204800); len(got) != 0 {
		t.Errorf("expected legacy tier-only 200K receipt with power_cap_w to pass, got %v", got)
	}
}

func TestStageBKFDNegativeDeltaInconclusive(t *testing.T) {
	root := t.TempDir()
	fixture.Write(t, root, map[string]string{
		"sys/class/kfd/kfd/proc/42/stats_0/evicted_ms": "50\n",
	})
	t.Setenv(hostroot.EnvVar, root)
	var dropped atomic.Bool
	fake := vllmtest.New(vllmtest.Config{Model: "test-model", RecallMode: "correct"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/completions" && dropped.CompareAndSwap(false, true) {
			fixture.Write(t, root, map[string]string{
				"sys/class/kfd/kfd/proc/42/stats_0/evicted_ms": "0\n",
			})
		}
		fake.ServeHTTP(w, r)
	}))
	defer srv.Close()

	res, err := Run(context.Background(), Options{
		URL: srv.URL, Quick: true, ServerPID: 42,
		Tiers: []TierSpec{{Name: "1K", PromptTokens: 1024}},
	}, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Receipt.Gates.KFDEvictedMSDelta != nil {
		t.Fatalf("expected nil KFDEvictedMSDelta on negative delta, got %d", *res.Receipt.Gates.KFDEvictedMSDelta)
	}
}

func TestIsDegenerateOrNaN(t *testing.T) {
	for _, bad := range []string{"", "   ", "val is NaN", "score: nan", "loss=-inf", "INF", "bad \ufffd char"} {
		if !isDegenerateOrNaN(bad) {
			t.Errorf("expected %q to be flagged", bad)
		}
	}
	for _, ok := range []string{" x x x x", "banana information finance", "infinity is abstract"} {
		if isDegenerateOrNaN(ok) {
			t.Errorf("expected %q to pass", ok)
		}
	}
}

func TestComputeMixedStalls(t *testing.T) {
	chunks := []time.Duration{
		10 * time.Millisecond,
		30 * time.Millisecond,  // gap 20ms (before bg window)
		330 * time.Millisecond, // gap 300ms (overlaps bg window -> stall250)
		900 * time.Millisecond, // gap 570ms (overlaps bg window -> stall250 & stall500)
		950 * time.Millisecond, // gap 50ms (after bg window)
	}
	p50, p95, maxGap, s250, s500 := computeMixedStalls(chunks, 100*time.Millisecond, 600*time.Millisecond)
	if s250 != 2 || s500 != 1 {
		t.Fatalf("stalls = (%d, %d), want (2, 1)", s250, s500)
	}
	if maxGap < 569 || maxGap > 571 {
		t.Errorf("maxGap = %.1f, want 570", maxGap)
	}
	if p50 <= 0 || p95 < p50 {
		t.Errorf("unexpected p50=%.1f p95=%.1f", p50, p95)
	}
}

func TestCompareToRecipeAndBench(t *testing.T) {
	target := &recipe.Recipe{
		ID: "demo",
		Spec: recipe.Spec{
			Receipts: []recipe.Receipt{{
				Stage: "B",
				ColdPrefill: []recipe.ColdPrefillPoint{
					{Tier: "64K", PromptTok: 65536, EffPFTokS: 1000},
					{Tier: "200K", PromptTok: 204800, EffPFTokS: 800},
				},
				DecodeC1: &recipe.DecodeC1Spec{
					Math512: &recipe.DecodeCell{DecTokS: 50},
					Code512: &recipe.DecodeCell{DecTokS: 60},
				},
				Concurrent: []recipe.ConcurrentPoint{{C: 4, AggTokS: 200}},
			}},
		},
	}

	okRep := CompareToRecipe(recipe.Receipt{
		ColdPrefill: []recipe.ColdPrefillPoint{
			{Tier: "64K", PromptTok: 65536, EffPFTokS: 1020},
			{Tier: "200K", PromptTok: 204800, EffPFTokS: 810},
		},
		DecodeC1: &recipe.DecodeC1Spec{
			Math512: &recipe.DecodeCell{DecTokS: 52},
			Code512: &recipe.DecodeCell{DecTokS: 58},
		},
		Concurrent: []recipe.ConcurrentPoint{{C: 4, AggTokS: 195}},
	}, target)
	if okRep == nil || okRep.Status != "ok" || len(okRep.Items) != 4 {
		t.Fatalf("expected ok report with 4 items, got %+v", okRep)
	}

	impRep := CompareToRecipe(recipe.Receipt{
		DecodeC1: &recipe.DecodeC1Spec{Math512: &recipe.DecodeCell{DecTokS: 65}},
	}, target)
	if impRep == nil || impRep.Status != "improved" {
		t.Fatalf("expected improved report, got %+v", impRep)
	}

	regRep := CompareToRecipe(recipe.Receipt{
		DecodeC1: &recipe.DecodeC1Spec{Math512: &recipe.DecodeCell{DecTokS: 40}},
	}, target)
	if regRep == nil || regRep.Status != "regressed" {
		t.Fatalf("expected regressed report, got %+v", regRep)
	}

	benchRep := CompareBenchToRecipe(&bench.Result{
		Summary: &bench.Summary{
			SingleDecodeTokS:  51,
			SinglePrefillTokS: 1200,
			PeakOutputTokS:    195,
		},
	}, target)
	if benchRep == nil || benchRep.Status != "improved" || len(benchRep.Items) != 3 {
		t.Fatalf("expected improved bench report with 3 items, got %+v", benchRep)
	}
	if got := CompareToRecipe(recipe.Receipt{}, target); got != nil {
		t.Errorf("expected nil report when no metrics overlap, got %+v", got)
	}
	if got := CompareToRecipe(recipe.Receipt{DecodeC1: &recipe.DecodeC1Spec{Math512: &recipe.DecodeCell{DecTokS: math.NaN()}}}, target); got != nil {
		t.Errorf("expected nil report for NaN metric, got %+v", got)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	r1 := &Result{ID: "20261228T010203Z-aaa111", Time: now, URL: "http://127.0.0.1:8000", Model: "m", Stage: "partial", Pass: true}
	r2 := &Result{ID: "20261228T010204Z-bbb222", Time: now.Add(time.Second), URL: "http://127.0.0.1:8000", Model: "m", Stage: "B", Pass: false}

	if _, err := Save(r1); err != nil {
		t.Fatalf("Save r1: %v", err)
	}
	if _, err := Save(r2); err != nil {
		t.Fatalf("Save r2: %v", err)
	}
	list, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].ID != r1.ID || list[1].ID != r2.ID {
		t.Fatalf("unexpected List: %+v", list)
	}
	got, err := Get("20261228T010203Z-a")
	if err != nil || got.ID != r1.ID {
		t.Fatalf("Get prefix: got %+v, err %v", got, err)
	}
	if _, err := Get("20261228T"); err == nil {
		t.Errorf("expected ambiguous prefix error")
	}
	for _, badID := range []string{"../evil", `bad\id`, ".", "..", "a*b", "a?b", "[a]"} {
		if _, err := Get(badID); err == nil {
			t.Errorf("Get(%q): expected rejection", badID)
		}
		if _, err := Save(&Result{ID: badID, Time: now}); err == nil {
			t.Errorf("Save(%q): expected rejection", badID)
		}
	}
	if _, err := Get("missing"); err == nil {
		t.Errorf("expected not found error")
	}
}
