package harness

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func fptr(v float64) *float64 {
	if !isFinite(v) {
		return nil
	}
	return &v
}

func finitePtr(p *float64) *float64 {
	if p == nil || !isFinite(*p) {
		return nil
	}
	v := *p
	return &v
}

func finiteValues(vals []float64) []float64 {
	out := make([]float64, 0, len(vals))
	for _, v := range vals {
		if isFinite(v) {
			out = append(out, v)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func updateMax(dst **float64, v float64) {
	if !isFinite(v) {
		return
	}
	if *dst == nil || v > **dst {
		*dst = fptr(v)
	}
}

func hasMetrics(s *Summary) bool {
	return len(s.Rows) > 0 ||
		s.DecodeC1TokS != nil ||
		s.PeakAggTokS != nil ||
		s.PrefillMaxTokS != nil ||
		s.TTFTP50MS != nil ||
		s.SpecAcceptPct != nil ||
		s.AccuracyPct != nil
}

func median(vals []float64) (float64, bool) {
	cp := finiteValues(vals)
	if len(cp) == 0 {
		return 0, false
	}
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2], true
	}
	res := (cp[n/2-1] + cp[n/2]) / 2
	if !isFinite(res) {
		return 0, false
	}
	return res, true
}

func mean(vals []float64) (float64, bool) {
	finite := finiteValues(vals)
	if len(finite) == 0 {
		return 0, false
	}
	s := 0.0
	for _, v := range finite {
		s += v
	}
	res := s / float64(len(finite))
	if !isFinite(res) {
		return 0, false
	}
	return res, true
}

func shortCtx(n int) string {
	switch {
	case n <= 0:
		return "0K"
	case n >= 1024 && n%1024 == 0:
		return fmt.Sprintf("%dK", n/1024)
	case n >= 1000 && n%1000 == 0:
		return fmt.Sprintf("%dK", n/1000)
	default:
		return strconv.Itoa(n)
	}
}

func buildHeadline(s *Summary) string {
	var parts []string
	if s.DecodeC1TokS != nil {
		parts = append(parts, fmt.Sprintf("%.1f tok/s c=1", *s.DecodeC1TokS))
	}
	if s.PeakAggTokS != nil {
		parts = append(parts, fmt.Sprintf("%.1f tok/s peak agg", *s.PeakAggTokS))
	}
	if s.PrefillMaxTokS != nil {
		parts = append(parts, fmt.Sprintf("%.0f tok/s prefill", *s.PrefillMaxTokS))
	}
	if s.SpecAcceptPct != nil {
		parts = append(parts, fmt.Sprintf("%.1f%% spec accept", *s.SpecAcceptPct))
	}
	if s.AccuracyPct != nil {
		parts = append(parts, fmt.Sprintf("%.1f%% accuracy", *s.AccuracyPct))
	}
	return strings.Join(parts, " · ")
}
