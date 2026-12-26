package harness

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func TestParseResultEdgeCases(t *testing.T) {
	t.Run("empty and malformed json return nil", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			parser string
			data   string
		}{
			{"empty", "", ""},
			{"malformed", "", "{not-json"},
			{"null", "generic", "null"},
			{"array", "", "[1,2,3]"},
			{"number", "specbench", "42"},
		} {
			if got := ParseResult(tc.parser, []byte(tc.data)); got != nil {
				t.Errorf("%s: ParseResult(%q, %q) = %+v, want nil", tc.name, tc.parser, tc.data, got)
			}
		}
	})

	t.Run("empty structured payloads fall back to generic", func(t *testing.T) {
		for _, tc := range []struct {
			parser string
			data   string
		}{
			{"betterbench", `{}`},
			{"lil-bench", `{}`},
			{"specbench", `{"specbench":{}}`},
			{"broodbench", `{"summary":[]}`},
			{"qualitybench", `{"tasks":{}}`},
		} {
			got := ParseResult(tc.parser, []byte(tc.data))
			if got == nil || got.Format != "generic" {
				t.Errorf("parser %q on %s: got %+v, want generic fallback", tc.parser, tc.data, got)
			}
		}
	})

	t.Run("overflow multipliers do not emit Inf", func(t *testing.T) {
		sb := `{"specbench":{"coding":[{"server_decode_tok_s":10,"acceptance_rate":1e308,"ttft_s":1e308}]}}`
		s := ParseResult("specbench", []byte(sb))
		if s == nil || s.SpecAcceptPct != nil || s.TTFTP50MS != nil {
			t.Fatalf("specbench overflow = %+v", s)
		}
		if _, err := json.Marshal(s); err != nil {
			t.Fatalf("specbench summary not serializable: %v", err)
		}

		bb := `{"summary":[{"model":"m","passed":1,"graded":1,"accuracy":1e308}],"cases":[]}`
		s = ParseResult("broodbench", []byte(bb))
		if s == nil || s.AccuracyPct != nil {
			t.Fatalf("broodbench overflow = %+v", s)
		}
		if len(s.Rows) != 1 || s.Rows[0].Extra != "1/1" {
			t.Errorf("broodbench row = %+v, want extra=1/1", s.Rows)
		}

		lb := `{"schema":"lil-bench-result/1","summary":{"decode":[{"concurrency":1,"context":0,"per_user_tok_s":50,"tok_s":50,"ttft_p50":1e308}]}}`
		s = ParseResult("lil-bench", []byte(lb))
		if s == nil || s.TTFTP50MS != nil {
			t.Fatalf("lil-bench overflow = %+v", s)
		}
	})
}

func TestNumericHelpersIgnoreNonFinite(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	if m, ok := median([]float64{nan, inf, 10, 20}); !ok || m != 15 {
		t.Errorf("median = %v, %v; want 15, true", m, ok)
	}
	if _, ok := median([]float64{nan, inf}); ok {
		t.Errorf("median of only non-finite should return false")
	}
	if m, ok := mean([]float64{nan, inf, 10, 30}); !ok || m != 20 {
		t.Errorf("mean = %v, %v; want 20, true", m, ok)
	}
	if _, ok := mean([]float64{math.MaxFloat64, math.MaxFloat64}); ok {
		t.Errorf("mean overflow should return false")
	}
	if _, ok := normalizePct(nan); ok {
		t.Errorf("normalizePct(NaN) should return false")
	}
	if _, ok := normalizePct(inf); ok {
		t.Errorf("normalizePct(Inf) should return false")
	}
	base := 10.0
	p := &base
	updateMax(&p, inf)
	updateMax(&p, nan)
	if p == nil || *p != 10.0 {
		t.Errorf("updateMax should ignore non-finite values, got %v", p)
	}
}

func TestCompareRunsEdgeCases(t *testing.T) {
	now := time.Now().UTC()
	makeRun := func(id string, s *Summary) *RunRecord {
		return &RunRecord{ID: id, Tool: "betterbench", StartedAt: now, Summary: s}
	}

	if _, err := CompareRuns(makeRun("", &Summary{}), makeRun("r2", &Summary{})); err == nil || !strings.Contains(err.Error(), "id") {
		t.Errorf("empty base id err = %v", err)
	}
	if _, err := CompareRuns(makeRun("r1", &Summary{}), makeRun("", &Summary{})); err == nil || !strings.Contains(err.Error(), "id") {
		t.Errorf("empty cand id err = %v", err)
	}
	if _, err := CompareRuns(makeRun("r1", &Summary{}), makeRun("r1", &Summary{})); err == nil || !strings.Contains(err.Error(), "itself") {
		t.Errorf("duplicate id err = %v", err)
	}

	nan := math.NaN()
	inf := math.Inf(1)
	cmp, err := CompareRuns(
		makeRun("r1", &Summary{DecodeC1TokS: &nan, PeakAggTokS: fptr(100)}),
		makeRun("r2", &Summary{DecodeC1TokS: fptr(50), PeakAggTokS: &inf}),
	)
	if err != nil {
		t.Fatalf("CompareRuns: %v", err)
	}
	for _, h := range cmp.Headlines {
		if h.Verdict != "na" {
			t.Errorf("headline %s verdict = %q, want na", h.Metric, h.Verdict)
		}
	}
	if _, err := json.Marshal(cmp); err != nil {
		t.Fatalf("comparison with sanitized non-finite floats must marshal: %v", err)
	}
}

func TestStoreSafeRunIDRejectsTraversal(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	for _, bad := range []string{"", ".", "..", "../escape", "a/b", `a\b`, " lead", "trail ", "bad\x00id"} {
		if safeRunID(bad) {
			t.Errorf("safeRunID(%q) = true, want false", bad)
		}
		if _, err := GetRun(bad); err == nil || !strings.Contains(err.Error(), "invalid run id") {
			t.Errorf("GetRun(%q) err = %v, want invalid run id", bad, err)
		}
		if _, err := Delete(bad); err == nil || !strings.Contains(err.Error(), "invalid run id") {
			t.Errorf("Delete(%q) err = %v, want invalid run id", bad, err)
		}
		if err := saveRecord(&RunRecord{ID: bad}); err == nil || !strings.Contains(err.Error(), "invalid run id") {
			t.Errorf("saveRecord(%q) err = %v, want invalid run id", bad, err)
		}
	}
}
