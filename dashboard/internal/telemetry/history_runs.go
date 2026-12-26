package telemetry

import (
	"math"
	"sort"
)

// RunSample is one engine's metrics recorded alongside a GPU history point.
type RunSample struct {
	Name            string
	Engine          string
	Model           string
	Source          string
	Discovered      bool
	HasStats        bool
	GenTokS         float64
	PromptTokS      float64
	RequestsRunning float64
	RequestsWaiting float64
	KVCacheUsage    float64
}

// RunHistorySeries is the history of one inference engine: one value per
// point. Entries are null where the engine was not running or reported no
// metrics.
type RunHistorySeries struct {
	Name            string     `json:"name"`
	Engine          string     `json:"engine,omitempty"`
	Model           string     `json:"model,omitempty"`
	Source          string     `json:"source,omitempty"`
	Discovered      bool       `json:"discovered,omitempty"`
	GenTokS         []*float64 `json:"gen_tok_s"`
	PromptTokS      []*float64 `json:"prompt_tok_s"`
	RequestsRunning []*float64 `json:"requests_running"`
	RequestsWaiting []*float64 `json:"requests_waiting"`
	KVCacheUsage    []*float64 `json:"kv_cache_usage"`
}

// runPoint is what the history keeps of one engine at one ring point.
type runPoint struct {
	name            string
	engine          string
	model           string
	source          string
	discovered      bool
	hasStats        bool
	genTokS         float64
	promptTokS      float64
	requestsRunning float64
	requestsWaiting float64
	kvCacheUsage    float64
}

// buildRunSeries builds one downsampled series per engine present in sel,
// sorted deterministically by engine name. Missing points remain null gaps.
func buildRunSeries(sel []point, bucketOf []int, buckets int) []RunHistorySeries {
	names := runNames(sel)
	if len(names) == 0 {
		return nil
	}
	out := make([]RunHistorySeries, 0, len(names))
	for _, name := range names {
		s := RunHistorySeries{Name: name}
		gen := make([]sampleValue, 0, len(sel))
		prompt := make([]sampleValue, 0, len(sel))
		running := make([]sampleValue, 0, len(sel))
		waiting := make([]sampleValue, 0, len(sel))
		kv := make([]sampleValue, 0, len(sel))
		for _, p := range sel {
			var rp *runPoint
			for i := range p.runs {
				if p.runs[i].name == name {
					rp = &p.runs[i]
					break
				}
			}
			if rp == nil {
				gen = append(gen, sampleValue{})
				prompt = append(prompt, sampleValue{})
				running = append(running, sampleValue{})
				waiting = append(waiting, sampleValue{})
				kv = append(kv, sampleValue{})
				continue
			}
			if rp.engine != "" {
				s.Engine = rp.engine
			}
			if rp.model != "" {
				s.Model = rp.model
			}
			s.Source = rp.source
			s.Discovered = rp.discovered
			if !rp.hasStats {
				gen = append(gen, sampleValue{})
				prompt = append(prompt, sampleValue{})
				running = append(running, sampleValue{})
				waiting = append(waiting, sampleValue{})
				kv = append(kv, sampleValue{})
				continue
			}
			gen = append(gen, measured(rp.genTokS))
			prompt = append(prompt, measured(rp.promptTokS))
			running = append(running, measured(rp.requestsRunning))
			waiting = append(waiting, measured(rp.requestsWaiting))
			kv = append(kv, measured(rp.kvCacheUsage))
		}
		s.GenTokS = temps(minMax(gen, bucketOf, buckets))
		s.PromptTokS = temps(minMax(prompt, bucketOf, buckets))
		s.RequestsRunning = temps(minMax(running, bucketOf, buckets))
		s.RequestsWaiting = temps(minMax(waiting, bucketOf, buckets))
		s.KVCacheUsage = temps(minMax(kv, bucketOf, buckets))
		out = append(out, s)
	}
	return out
}

// runNames returns the distinct engine names present in sel, sorted.
func runNames(sel []point) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range sel {
		for _, r := range p.runs {
			if r.name == "" || seen[r.name] {
				continue
			}
			seen[r.name] = true
			out = append(out, r.name)
		}
	}
	sort.Strings(out)
	return out
}

// copyRunPoints converts external RunSample values to compact ring entries.
func copyRunPoints(runs []RunSample) []runPoint {
	if len(runs) == 0 {
		return nil
	}
	out := make([]runPoint, len(runs))
	for i, r := range runs {
		out[i] = runPoint{
			name:            r.Name,
			engine:          r.Engine,
			model:           r.Model,
			source:          r.Source,
			discovered:      r.Discovered,
			hasStats:        r.HasStats,
			genTokS:         round1(r.GenTokS),
			promptTokS:      round1(r.PromptTokS),
			requestsRunning: r.RequestsRunning,
			requestsWaiting: r.RequestsWaiting,
			kvCacheUsage:    round3(r.KVCacheUsage),
		}
	}
	return out
}

// sampleValue is one value of a series and whether it was measured.
type sampleValue struct {
	v  float64
	ok bool
}

// measured is a value that was measured.
func measured(v float64) sampleValue { return sampleValue{v: v, ok: true} }

// optional is a value that may be missing.
func optional(v *float64) sampleValue {
	if v == nil {
		return sampleValue{}
	}
	return measured(*v)
}

// optionalInt is an integer that may be missing.
func optionalInt(v *int) sampleValue {
	if v == nil {
		return sampleValue{}
	}
	return measured(float64(*v))
}

// minMax keeps the lowest and the highest measured value of every bucket,
// in the order of the window: the two values of a bucket are written in the
// order of the samples, so the line never steps back in time. A bucket
// without a measurement keeps two gaps, so a gap stays a gap. A window that
// is not downsampled keeps its values as they are.
func minMax(vals []sampleValue, bucketOf []int, buckets int) []sampleValue {
	if bucketOf == nil {
		out := make([]sampleValue, len(vals))
		copy(out, vals)
		return out
	}
	lo := make([]int, buckets)
	hi := make([]int, buckets)
	for i := range lo {
		lo[i] = -1
		hi[i] = -1
	}
	for i, v := range vals {
		if !v.ok {
			continue
		}
		b := bucketOf[i]
		if lo[b] < 0 || v.v < vals[lo[b]].v {
			lo[b] = i
		}
		if hi[b] < 0 || v.v > vals[hi[b]].v {
			hi[b] = i
		}
	}
	out := make([]sampleValue, 0, 2*buckets)
	for b := range buckets {
		switch {
		case lo[b] < 0:
			out = append(out, sampleValue{}, sampleValue{})
		case lo[b] == hi[b]:
			out = append(out, vals[lo[b]], vals[lo[b]])
		case lo[b] < hi[b]:
			out = append(out, vals[lo[b]], vals[hi[b]])
		default:
			out = append(out, vals[hi[b]], vals[lo[b]])
		}
	}
	return out
}

// floats writes the values of a series that are always measured.
func floats(vals []sampleValue) []float64 {
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = v.v
	}
	return out
}

// uints writes the values of a series that are always measured.
func uints(vals []sampleValue) []uint64 {
	out := make([]uint64, len(vals))
	for i, v := range vals {
		out[i] = uint64(v.v)
	}
	return out
}

// temps writes the values of a series that may be missing.
func temps(vals []sampleValue) []*float64 {
	out := make([]*float64, len(vals))
	for i, v := range vals {
		if !v.ok {
			continue
		}
		f := v.v
		out[i] = &f
	}
	return out
}

// clocks writes the integers of a series that may be missing.
func clocks(vals []sampleValue) []*int {
	out := make([]*int, len(vals))
	for i, v := range vals {
		if !v.ok {
			continue
		}
		n := int(v.v)
		out[i] = &n
	}
	return out
}

// round1 rounds a value to one decimal: the history holds hundreds of
// points and the reader does not need more.
func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}

// round3 rounds a ratio (such as KV cache usage 0..1) to three decimals.
func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
