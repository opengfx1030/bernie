package harness

import (
	"encoding/json"
	"fmt"
	"strings"
)

func isQualityBench(probe map[string]json.RawMessage) bool {
	has := func(k string) bool {
		v, ok := probe[k]
		return ok && strings.TrimSpace(string(v)) != "null"
	}
	return has("qualitybench_version") || (has("tasks") && !has("summary") && !has("cases"))
}

type qualityTask struct {
	Name     string   `json:"name"`
	Task     string   `json:"task"`
	Accuracy *float64 `json:"accuracy"`
	Score    *float64 `json:"score"`
	PassRate *float64 `json:"pass_rate"`
	Passed   *int     `json:"passed"`
	Total    *int     `json:"total"`
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func normalizePct(v float64) (float64, bool) {
	if !isFinite(v) {
		return 0, false
	}
	if v >= 0 && v <= 1.0 {
		return v * 100.0, true
	}
	return v, true
}

func firstFinitePct(vals ...*float64) (float64, bool) {
	for _, p := range vals {
		if p == nil {
			continue
		}
		if pct, ok := normalizePct(*p); ok {
			return pct, true
		}
	}
	return 0, false
}

func qualityTaskRow(name string, t qualityTask) (MetricRow, float64, bool) {
	name = firstNonEmpty(name, t.Name, t.Task)
	pct, ok := firstFinitePct(t.Accuracy, t.PassRate, t.Score)
	if !ok && t.Passed != nil && t.Total != nil && *t.Total > 0 {
		p := (float64(*t.Passed) / float64(*t.Total)) * 100.0
		if isFinite(p) {
			pct, ok = p, true
		}
	}
	if !ok {
		return MetricRow{}, 0, false
	}
	extra := fmt.Sprintf("%.1f%%", pct)
	if t.Passed != nil && t.Total != nil && *t.Total > 0 {
		extra = fmt.Sprintf("%d/%d (%.1f%%)", *t.Passed, *t.Total, pct)
	}
	return MetricRow{Group: "task/" + name, Extra: extra}, pct, true
}

func parseQualityBench(data []byte) *Summary {
	var doc struct {
		Accuracy        *float64        `json:"accuracy"`
		OverallAccuracy *float64        `json:"overall_accuracy"`
		Score           *float64        `json:"score"`
		Tasks           json.RawMessage `json:"tasks"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	s := &Summary{Format: "qualitybench"}
	var accs []float64

	trimmed := strings.TrimSpace(string(doc.Tasks))
	switch {
	case strings.HasPrefix(trimmed, "{"):
		var taskMap map[string]qualityTask
		if json.Unmarshal(doc.Tasks, &taskMap) == nil {
			for _, k := range sortedKeys(taskMap) {
				if row, pct, ok := qualityTaskRow(k, taskMap[k]); ok {
					s.Rows = append(s.Rows, row)
					accs = append(accs, pct)
				}
			}
		}
	case strings.HasPrefix(trimmed, "["):
		var taskList []qualityTask
		if json.Unmarshal(doc.Tasks, &taskList) == nil {
			for i, t := range taskList {
				name := firstNonEmpty(t.Name, t.Task, fmt.Sprintf("%d", i))
				if row, pct, ok := qualityTaskRow(name, t); ok {
					s.Rows = append(s.Rows, row)
					accs = append(accs, pct)
				}
			}
		}
	}

	if v, ok := firstFinitePct(doc.OverallAccuracy, doc.Accuracy, doc.Score); ok {
		s.AccuracyPct = fptr(v)
	} else if a, ok := mean(accs); ok {
		s.AccuracyPct = fptr(a)
	}
	if !hasMetrics(s) {
		return nil
	}
	s.Headline = buildHeadline(s)
	return s
}
