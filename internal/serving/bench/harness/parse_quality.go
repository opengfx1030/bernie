package harness

import (
	"encoding/json"
	"fmt"
	"sort"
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

func normalizePct(v float64) float64 {
	if v >= 0 && v <= 1.0 {
		return v * 100.0
	}
	return v
}

func qualityTaskRow(name string, t qualityTask) (MetricRow, float64, bool) {
	if name == "" {
		name = t.Name
	}
	if name == "" {
		name = t.Task
	}
	var (
		pct float64
		ok  bool
	)
	switch {
	case t.Accuracy != nil:
		pct, ok = normalizePct(*t.Accuracy), true
	case t.PassRate != nil:
		pct, ok = normalizePct(*t.PassRate), true
	case t.Score != nil:
		pct, ok = normalizePct(*t.Score), true
	case t.Passed != nil && t.Total != nil && *t.Total > 0:
		pct, ok = (float64(*t.Passed)/float64(*t.Total))*100.0, true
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
			keys := make([]string, 0, len(taskMap))
			for k := range taskMap {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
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
				name := t.Name
				if name == "" {
					name = t.Task
				}
				if name == "" {
					name = fmt.Sprintf("%d", i)
				}
				if row, pct, ok := qualityTaskRow(name, t); ok {
					s.Rows = append(s.Rows, row)
					accs = append(accs, pct)
				}
			}
		}
	}

	switch {
	case doc.OverallAccuracy != nil:
		s.AccuracyPct = fptr(normalizePct(*doc.OverallAccuracy))
	case doc.Accuracy != nil:
		s.AccuracyPct = fptr(normalizePct(*doc.Accuracy))
	case doc.Score != nil:
		s.AccuracyPct = fptr(normalizePct(*doc.Score))
	default:
		if a, ok := mean(accs); ok {
			s.AccuracyPct = fptr(a)
		}
	}
	if s.AccuracyPct == nil && len(s.Rows) == 0 {
		return nil
	}
	s.Headline = buildHeadline(s)
	return s
}
