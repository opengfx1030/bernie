package harness

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Summary holds normalized headline numbers and rows extracted from any
// supported benchmark harness JSON output.
type Summary struct {
	Format         string      `json:"format"`
	Headline       string      `json:"headline,omitempty"`
	DecodeC1TokS   *float64    `json:"decode_c1_tok_s,omitempty"`
	PeakAggTokS    *float64    `json:"peak_agg_tok_s,omitempty"`
	PrefillMaxTokS *float64    `json:"prefill_max_tok_s,omitempty"`
	TTFTP50MS      *float64    `json:"ttft_p50_ms,omitempty"`
	SpecAcceptPct  *float64    `json:"spec_accept_pct,omitempty"`
	AccuracyPct    *float64    `json:"accuracy_pct,omitempty"`
	Rows           []MetricRow `json:"rows,omitempty"`
}

// MetricRow is one comparable row extracted from a harness result.
type MetricRow struct {
	Group      string   `json:"group"`
	DecodeTokS *float64 `json:"decode_tok_s,omitempty"`
	AggTokS    *float64 `json:"agg_tok_s,omitempty"`
	PrefillTPS *float64 `json:"prefill_tok_s,omitempty"`
	TTFTMS     *float64 `json:"ttft_ms,omitempty"`
	AcceptPct  *float64 `json:"accept_pct,omitempty"`
	Extra      string   `json:"extra,omitempty"`
}

// ParseResult parses raw JSON output from a benchmark harness into a Summary.
// It auto-detects the format when parser is empty or "generic" and falls back
// gracefully without returning an error.
func ParseResult(parser string, data []byte) *Summary {
	if len(data) == 0 {
		return nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil || probe == nil {
		return nil
	}
	format := strings.TrimSpace(strings.ToLower(parser))
	if format == "" || format == "generic" {
		switch {
		case probe["betterbench_version"] != nil || probe["single_stream"] != nil:
			format = "betterbench"
		case probe["schema"] != nil && strings.Contains(string(probe["schema"]), "lil-bench-result"):
			format = "lil-bench"
		case probe["specbench"] != nil:
			format = "specbench"
		case probe["summary"] != nil && probe["cases"] != nil:
			format = "broodbench"
		case isQualityBench(probe):
			format = "qualitybench"
		default:
			format = "generic"
		}
	}
	var s *Summary
	switch format {
	case "betterbench":
		s = parseBetterBench(data)
	case "lil-bench":
		s = parseLILBench(data)
	case "specbench":
		s = parseSpecBench(data)
	case "broodbench":
		s = parseBroodBench(data)
	case "qualitybench":
		s = parseQualityBench(data)
	}
	if s != nil {
		return s
	}
	return &Summary{Format: "generic", Headline: "JSON result saved"}
}

func parseBetterBench(data []byte) *Summary {
	var doc struct {
		SingleStream map[string][]struct {
			OK        bool    `json:"ok"`
			DecodeTPS float64 `json:"decode_tps"`
			TTFTMS    float64 `json:"ttft_ms"`
		} `json:"single_stream"`
		Concurrency []struct {
			Level        int       `json:"level"`
			AggregateTPS float64   `json:"aggregate_tps"`
			DecodeTPS    []float64 `json:"decode_tps"`
			TTFTMS       []float64 `json:"ttft_ms"`
		} `json:"concurrency"`
		Prefill []struct {
			TargetDepth int       `json:"target_depth"`
			PPTPS       []float64 `json:"pp_tps"`
			TTFTMS      []float64 `json:"ttft_ms"`
		} `json:"prefill"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	s := &Summary{Format: "betterbench"}
	var allDec, allTTFT []float64
	for _, cat := range sortedKeys(doc.SingleStream) {
		var decs, ttfts []float64
		for _, item := range doc.SingleStream[cat] {
			if !item.OK {
				continue
			}
			if isFinite(item.DecodeTPS) && item.DecodeTPS > 0 {
				decs = append(decs, item.DecodeTPS)
				allDec = append(allDec, item.DecodeTPS)
			}
			if isFinite(item.TTFTMS) && item.TTFTMS > 0 {
				ttfts = append(ttfts, item.TTFTMS)
				allTTFT = append(allTTFT, item.TTFTMS)
			}
		}
		if m, ok := median(decs); ok {
			row := MetricRow{Group: "decode/" + cat, DecodeTokS: fptr(m)}
			if t, ok := median(ttfts); ok {
				row.TTFTMS = fptr(t)
			}
			s.Rows = append(s.Rows, row)
		}
	}
	if m, ok := median(allDec); ok {
		s.DecodeC1TokS = fptr(m)
	}
	if t, ok := median(allTTFT); ok {
		s.TTFTP50MS = fptr(t)
	}
	for _, c := range doc.Concurrency {
		updateMax(&s.PeakAggTokS, c.AggregateTPS)
		row := MetricRow{Group: fmt.Sprintf("concurrency/c=%d", c.Level), AggTokS: fptr(c.AggregateTPS)}
		if m, ok := median(c.DecodeTPS); ok {
			row.DecodeTokS = fptr(m)
		}
		if t, ok := median(c.TTFTMS); ok {
			row.TTFTMS = fptr(t)
		}
		s.Rows = append(s.Rows, row)
	}
	for _, p := range doc.Prefill {
		m, ok := median(p.PPTPS)
		if !ok {
			continue
		}
		updateMax(&s.PrefillMaxTokS, m)
		row := MetricRow{Group: fmt.Sprintf("prefill/%s", shortCtx(p.TargetDepth)), PrefillTPS: fptr(m)}
		if t, ok := median(p.TTFTMS); ok {
			row.TTFTMS = fptr(t)
		}
		s.Rows = append(s.Rows, row)
	}
	if !hasMetrics(s) {
		return nil
	}
	s.Headline = buildHeadline(s)
	return s
}

func parseLILBench(data []byte) *Summary {
	var doc struct {
		Summary struct {
			Decode []struct {
				Concurrency      int      `json:"concurrency"`
				Context          int      `json:"context"`
				TokS             float64  `json:"tok_s"`
				PerUserTokS      float64  `json:"per_user_tok_s"`
				TTFTP50          float64  `json:"ttft_p50"`
				SpecAcceptLength *float64 `json:"spec_accept_length"`
			} `json:"decode"`
			Prefill map[string]struct {
				PromptTokens int     `json:"prompt_tokens"`
				TokPerSec    float64 `json:"tok_per_sec"`
				TTFTSeconds  float64 `json:"ttft_seconds"`
			} `json:"prefill"`
		} `json:"summary"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	s := &Summary{Format: "lil-bench"}
	for _, d := range doc.Summary.Decode {
		row := MetricRow{
			Group:      fmt.Sprintf("c=%d/%s", d.Concurrency, shortCtx(d.Context)),
			DecodeTokS: fptr(d.PerUserTokS),
			AggTokS:    fptr(d.TokS),
			TTFTMS:     fptr(d.TTFTP50 * 1000),
		}
		if d.SpecAcceptLength != nil && isFinite(*d.SpecAcceptLength) {
			row.Extra = fmt.Sprintf("accept len %.2f", *d.SpecAcceptLength)
		}
		s.Rows = append(s.Rows, row)
		if d.Concurrency == 1 && d.Context == 0 {
			s.DecodeC1TokS = fptr(d.PerUserTokS)
			s.TTFTP50MS = fptr(d.TTFTP50 * 1000)
		}
		updateMax(&s.PeakAggTokS, d.TokS)
	}
	keys := sortedKeys(doc.Summary.Prefill)
	sort.Slice(keys, func(i, j int) bool {
		a, _ := strconv.Atoi(keys[i])
		b, _ := strconv.Atoi(keys[j])
		return a < b
	})
	for _, k := range keys {
		p := doc.Summary.Prefill[k]
		updateMax(&s.PrefillMaxTokS, p.TokPerSec)
		n, _ := strconv.Atoi(k)
		s.Rows = append(s.Rows, MetricRow{
			Group:      "prefill/" + shortCtx(n),
			PrefillTPS: fptr(p.TokPerSec),
			TTFTMS:     fptr(p.TTFTSeconds * 1000),
		})
	}
	if !hasMetrics(s) {
		return nil
	}
	s.Headline = buildHeadline(s)
	return s
}

func parseSpecBench(data []byte) *Summary {
	var doc struct {
		Specbench map[string][]struct {
			ClientDecodeTokS float64 `json:"client_decode_tok_s"`
			ServerDecodeTokS float64 `json:"server_decode_tok_s"`
			AcceptanceRate   float64 `json:"acceptance_rate"`
			TTFTS            float64 `json:"ttft_s"`
		} `json:"specbench"`
	}
	if json.Unmarshal(data, &doc) != nil || len(doc.Specbench) == 0 {
		return nil
	}
	s := &Summary{Format: "specbench"}
	var allDec, allAcc, allTTFT []float64
	for _, name := range sortedKeys(doc.Specbench) {
		var decs, accs, ttfts []float64
		for _, item := range doc.Specbench[name] {
			tps := item.ServerDecodeTokS
			if !isFinite(tps) || tps <= 0 {
				tps = item.ClientDecodeTokS
			}
			if isFinite(tps) && tps > 0 {
				decs = append(decs, tps)
				allDec = append(allDec, tps)
			}
			if isFinite(item.AcceptanceRate) && item.AcceptanceRate > 0 {
				pct := item.AcceptanceRate * 100
				if isFinite(pct) {
					accs = append(accs, pct)
					allAcc = append(allAcc, pct)
				}
			}
			if isFinite(item.TTFTS) && item.TTFTS > 0 {
				ms := item.TTFTS * 1000
				if isFinite(ms) {
					ttfts = append(ttfts, ms)
					allTTFT = append(allTTFT, ms)
				}
			}
		}
		row := MetricRow{Group: "specbench/" + name}
		if m, ok := mean(decs); ok {
			row.DecodeTokS = fptr(m)
		}
		if m, ok := mean(accs); ok {
			row.AcceptPct = fptr(m)
		}
		if m, ok := mean(ttfts); ok {
			row.TTFTMS = fptr(m)
		}
		s.Rows = append(s.Rows, row)
	}
	if m, ok := mean(allDec); ok {
		s.DecodeC1TokS = fptr(m)
	}
	if m, ok := mean(allAcc); ok {
		s.SpecAcceptPct = fptr(m)
	}
	if m, ok := mean(allTTFT); ok {
		s.TTFTP50MS = fptr(m)
	}
	s.Headline = buildHeadline(s)
	return s
}

func parseBroodBench(data []byte) *Summary {
	var doc struct {
		Summary []struct {
			Model    string  `json:"model"`
			Passed   int     `json:"passed"`
			Graded   int     `json:"graded"`
			Accuracy float64 `json:"accuracy"`
		} `json:"summary"`
	}
	if json.Unmarshal(data, &doc) != nil || len(doc.Summary) == 0 {
		return nil
	}
	s := &Summary{Format: "broodbench"}
	var accs []float64
	for _, m := range doc.Summary {
		extra := fmt.Sprintf("%d/%d", m.Passed, m.Graded)
		if pct := m.Accuracy * 100; isFinite(pct) {
			accs = append(accs, pct)
			extra = fmt.Sprintf("%d/%d (%.1f%%)", m.Passed, m.Graded, pct)
		}
		s.Rows = append(s.Rows, MetricRow{
			Group: "model/" + m.Model,
			Extra: extra,
		})
	}
	if a, ok := mean(accs); ok {
		s.AccuracyPct = fptr(a)
	}
	if !hasMetrics(s) {
		return nil
	}
	s.Headline = buildHeadline(s)
	return s
}
