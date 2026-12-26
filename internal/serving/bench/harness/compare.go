package harness

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// RunRef identifies one side of a benchmark harness comparison.
type RunRef struct {
	ID        string    `json:"id"`
	Tool      string    `json:"tool"`
	ToolName  string    `json:"tool_name,omitempty"`
	Model     string    `json:"model,omitempty"`
	Engine    string    `json:"engine,omitempty"`
	Tag       string    `json:"tag,omitempty"`
	StartedAt time.Time `json:"started_at"`
	Headline  string    `json:"headline,omitempty"`
}

// MetricDelta describes the change from base to cand for a single metric.
type MetricDelta struct {
	Metric         string   `json:"metric,omitempty"`
	Label          string   `json:"label,omitempty"`
	Unit           string   `json:"unit,omitempty"`
	HigherIsBetter bool     `json:"higher_is_better"`
	Base           *float64 `json:"base,omitempty"`
	Cand           *float64 `json:"cand,omitempty"`
	Delta          *float64 `json:"delta,omitempty"`
	PctChange      *float64 `json:"pct_change,omitempty"`
	Verdict        string   `json:"verdict"` // "better", "worse", "same", "na"
}

// RowComparison aligns one comparable MetricRow group across two runs.
type RowComparison struct {
	Group   string       `json:"group"`
	Decode  *MetricDelta `json:"decode,omitempty"`
	Agg     *MetricDelta `json:"agg,omitempty"`
	Prefill *MetricDelta `json:"prefill,omitempty"`
	TTFT    *MetricDelta `json:"ttft,omitempty"`
	Accept  *MetricDelta `json:"accept,omitempty"`
}

// Comparison is the normalized diff between a base run and a candidate run.
type Comparison struct {
	Base      RunRef          `json:"base"`
	Cand      RunRef          `json:"cand"`
	SameTool  bool            `json:"same_tool"`
	Warnings  []string        `json:"warnings,omitempty"`
	Headlines []MetricDelta   `json:"headlines"`
	Rows      []RowComparison `json:"rows,omitempty"`
}

const noiseBandPct = 2.0

func runRef(r *RunRecord) RunRef {
	ref := RunRef{
		ID:        r.ID,
		Tool:      r.Tool,
		ToolName:  r.ToolName,
		Model:     r.Model,
		Engine:    r.Engine,
		Tag:       r.Tag,
		StartedAt: r.StartedAt,
	}
	if r.Summary != nil {
		ref.Headline = r.Summary.Headline
	}
	return ref
}

func computeDelta(metric, label, unit string, higherIsBetter bool, base, cand *float64) MetricDelta {
	base = finitePtr(base)
	cand = finitePtr(cand)
	d := MetricDelta{
		Metric:         metric,
		Label:          label,
		Unit:           unit,
		HigherIsBetter: higherIsBetter,
		Base:           base,
		Cand:           cand,
		Verdict:        "na",
	}
	if base == nil || cand == nil {
		return d
	}
	delta := *cand - *base
	d.Delta = fptr(delta)
	if d.Delta == nil {
		return d
	}
	if *base == 0 {
		if *cand == 0 {
			d.Verdict = "same"
		} else if (higherIsBetter && delta > 0) || (!higherIsBetter && delta < 0) {
			d.Verdict = "better"
		} else {
			d.Verdict = "worse"
		}
		return d
	}
	pct := (delta / math.Abs(*base)) * 100.0
	d.PctChange = fptr(pct)
	if math.Abs(pct) < noiseBandPct {
		d.Verdict = "same"
	} else if (higherIsBetter && delta > 0) || (!higherIsBetter && delta < 0) {
		d.Verdict = "better"
	} else {
		d.Verdict = "worse"
	}
	return d
}

func optDelta(unit string, higherIsBetter bool, base, cand *float64) *MetricDelta {
	if base == nil && cand == nil {
		return nil
	}
	d := computeDelta("", "", unit, higherIsBetter, base, cand)
	return &d
}

func indexRows(rows []MetricRow, seen map[string]bool, order *[]string) map[string]MetricRow {
	byGroup := make(map[string]MetricRow, len(rows))
	for _, row := range rows {
		if !seen[row.Group] {
			seen[row.Group] = true
			*order = append(*order, row.Group)
		}
		if _, ok := byGroup[row.Group]; !ok {
			byGroup[row.Group] = row
		}
	}
	return byGroup
}

// CompareRuns compares two stored harness runs and returns headline and row deltas.
func CompareRuns(a, b *RunRecord) (*Comparison, error) {
	if a == nil || b == nil {
		return nil, errors.New("both runs are required for comparison")
	}
	if a.ID == "" || b.ID == "" {
		return nil, errors.New("both runs must have an id")
	}
	if a.ID == b.ID {
		return nil, fmt.Errorf("cannot compare run %q with itself", a.ID)
	}
	if a.Summary == nil {
		return nil, fmt.Errorf("base run %q has no parsed summary", a.ID)
	}
	if b.Summary == nil {
		return nil, fmt.Errorf("candidate run %q has no parsed summary", b.ID)
	}

	cmp := &Comparison{
		Base:      runRef(a),
		Cand:      runRef(b),
		SameTool:  a.Tool == b.Tool,
		Headlines: make([]MetricDelta, 0),
	}
	if a.Tool != b.Tool {
		cmp.Warnings = append(cmp.Warnings, fmt.Sprintf("runs use different harnesses (%s vs %s)", a.Tool, b.Tool))
	}
	if a.Model != "" && b.Model != "" && a.Model != b.Model {
		cmp.Warnings = append(cmp.Warnings, fmt.Sprintf("runs use different models (%s vs %s)", a.Model, b.Model))
	}

	headlineSpecs := []struct {
		key, label, unit string
		higherIsBetter   bool
		base, cand       *float64
	}{
		{"decode_c1_tok_s", "Decode c=1", "tok/s", true, a.Summary.DecodeC1TokS, b.Summary.DecodeC1TokS},
		{"peak_agg_tok_s", "Peak aggregate", "tok/s", true, a.Summary.PeakAggTokS, b.Summary.PeakAggTokS},
		{"prefill_max_tok_s", "Peak prefill", "tok/s", true, a.Summary.PrefillMaxTokS, b.Summary.PrefillMaxTokS},
		{"ttft_p50_ms", "TTFT p50", "ms", false, a.Summary.TTFTP50MS, b.Summary.TTFTP50MS},
		{"spec_accept_pct", "Spec accept", "%", true, a.Summary.SpecAcceptPct, b.Summary.SpecAcceptPct},
		{"accuracy_pct", "Accuracy", "%", true, a.Summary.AccuracyPct, b.Summary.AccuracyPct},
	}
	for _, h := range headlineSpecs {
		if h.base == nil && h.cand == nil {
			continue
		}
		cmp.Headlines = append(cmp.Headlines, computeDelta(h.key, h.label, h.unit, h.higherIsBetter, h.base, h.cand))
	}

	var order []string
	seen := make(map[string]bool, len(a.Summary.Rows)+len(b.Summary.Rows))
	aByGroup := indexRows(a.Summary.Rows, seen, &order)
	bByGroup := indexRows(b.Summary.Rows, seen, &order)
	for _, group := range order {
		ar := aByGroup[group]
		br := bByGroup[group]
		cmp.Rows = append(cmp.Rows, RowComparison{
			Group:   group,
			Decode:  optDelta("tok/s", true, ar.DecodeTokS, br.DecodeTokS),
			Agg:     optDelta("tok/s", true, ar.AggTokS, br.AggTokS),
			Prefill: optDelta("tok/s", true, ar.PrefillTPS, br.PrefillTPS),
			TTFT:    optDelta("ms", false, ar.TTFTMS, br.TTFTMS),
			Accept:  optDelta("%", true, ar.AcceptPct, br.AcceptPct),
		})
	}
	return cmp, nil
}
