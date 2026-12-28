package qualify

import (
	"fmt"
	"strings"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

const regressionBandPct = 10.0

// CompareToRecipe compares a qualification receipt against the first Stage B
// receipt of target (falling back to target's first receipt). It checks
// math512, code512, the highest matching cold_prefill tier, and c=4 agg_tok_s.
func CompareToRecipe(actual recipe.Receipt, target *recipe.Recipe) *RegressionReport {
	if target == nil || len(target.Receipts) == 0 {
		return nil
	}
	base := target.Receipts[0]
	for i := range target.Receipts {
		if target.Receipts[i].Stage == "B" {
			base = target.Receipts[i]
			break
		}
	}
	var items []RegressionItem
	add := func(metric string, exp, act float64) {
		if item, ok := compareMetric(metric, exp, act); ok {
			items = append(items, item)
		}
	}

	if base.DecodeC1 != nil && actual.DecodeC1 != nil {
		add("decode_c1.math512", decodeRate(base.DecodeC1.Math512), decodeRate(actual.DecodeC1.Math512))
		add("decode_c1.code512", decodeRate(base.DecodeC1.Code512), decodeRate(actual.DecodeC1.Code512))
	}

	if metric, exp, act, ok := highestMatchingColdTier(base.ColdPrefill, actual.ColdPrefill); ok {
		add(metric, exp, act)
	}

	expC4 := concurrentRate(base.Concurrent, 4)
	actC4 := concurrentRate(actual.Concurrent, 4)
	add("concurrent.c4.agg_tok_s", expC4, actC4)
	if len(items) == 0 {
		return nil
	}

	return &RegressionReport{
		RecipeID: target.ID,
		Status:   overallStatus(items),
		Items:    items,
	}
}

// CompareBenchToRecipe compares a standard bench.Result summary against the
// headline metrics of target's receipts.
func CompareBenchToRecipe(r *bench.Result, target *recipe.Recipe) *RegressionReport {
	if r == nil || r.Summary == nil || target == nil || len(target.Receipts) == 0 {
		return nil
	}
	h := recipe.ExtractPerfHeadline(target.Receipts)
	if h == nil {
		return nil
	}
	var items []RegressionItem
	add := func(metric string, exp, act float64) {
		if item, ok := compareMetric(metric, exp, act); ok {
			items = append(items, item)
		}
	}
	add("single_decode_tok_s", h.DecodeC1TokS, r.Summary.SingleDecodeTokS)
	add("single_prefill_tok_s", h.PrefillTokS, r.Summary.SinglePrefillTokS)
	add("peak_output_tok_s", h.PeakAggTokS, r.Summary.PeakOutputTokS)
	if len(items) == 0 {
		return nil
	}

	return &RegressionReport{
		RecipeID: target.ID,
		Status:   overallStatus(items),
		Items:    items,
	}
}

func compareMetric(metric string, expected, actual float64) (RegressionItem, bool) {
	if !(expected > 0 && actual > 0) {
		return RegressionItem{}, false
	}
	delta := (actual - expected) / expected * 100.0
	status := "ok"
	if delta < -regressionBandPct {
		status = "regressed"
	} else if delta > regressionBandPct {
		status = "improved"
	}
	return RegressionItem{
		Metric:   metric,
		Expected: expected,
		Actual:   actual,
		DeltaPct: delta,
		Status:   status,
	}, true
}

func overallStatus(items []RegressionItem) string {
	improved := false
	for _, it := range items {
		if it.Status == "regressed" {
			return "regressed"
		}
		if it.Status == "improved" {
			improved = true
		}
	}
	if improved {
		return "improved"
	}
	return "ok"
}

func decodeRate(c *recipe.DecodeCell) float64 {
	if c == nil {
		return 0
	}
	if c.DecTokS > 0 {
		return c.DecTokS
	}
	return c.TokS
}

func coldRate(p recipe.ColdPrefillPoint) float64 {
	if p.EffPFTokS > 0 {
		return p.EffPFTokS
	}
	return p.TokS
}

func coldLen(p recipe.ColdPrefillPoint) int {
	if p.PromptTok > 0 {
		return p.PromptTok
	}
	return p.PromptTokens
}

func highestMatchingColdTier(base, actual []recipe.ColdPrefillPoint) (metric string, exp, act float64, ok bool) {
	bestLen := -1
	for _, bp := range base {
		bRate := coldRate(bp)
		if bRate <= 0 {
			continue
		}
		for _, ap := range actual {
			aRate := coldRate(ap)
			if aRate <= 0 {
				continue
			}
			sameTier := bp.Tier != "" && ap.Tier != "" && strings.EqualFold(bp.Tier, ap.Tier)
			sameLen := coldLen(bp) > 0 && coldLen(bp) == coldLen(ap)
			if !sameTier && !sameLen {
				continue
			}
			curLen := max(coldLen(bp), coldLen(ap))
			if curLen > bestLen {
				bestLen = curLen
				label := ap.Tier
				if label == "" {
					label = bp.Tier
				}
				if label == "" {
					label = fmt.Sprintf("%d", curLen)
				}
				metric = "cold_prefill." + strings.ToLower(label)
				exp, act, ok = bRate, aRate, true
			}
		}
	}
	return metric, exp, act, ok
}

func concurrentRate(points []recipe.ConcurrentPoint, level int) float64 {
	for _, p := range points {
		c := p.C
		if c == 0 {
			c = p.Concurrency
		}
		if c == level {
			return p.AggTokS
		}
	}
	return 0
}
