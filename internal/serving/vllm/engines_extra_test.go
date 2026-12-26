package vllm

import (
	"math"
	"testing"
)

func TestDetectEnginePriorityExtra(t *testing.T) {
	tests := []struct {
		name string
		m    map[string]float64
		want string
	}{
		{
			name: "strata over vllm",
			m: map[string]float64{
				"vllm:num_requests_running": 1,
				"strata:live_tok_s":         42,
			},
			want: "strata",
		},
		{
			name: "tensorfold over vllm",
			m: map[string]float64{
				"vllm:num_requests_running":   1,
				"tensorfold:requests_running": 1,
			},
			want: "tensorfold",
		},
		{
			name: "strata over tensorfold and llama",
			m: map[string]float64{
				"llamacpp:requests_processing": 1,
				"tensorfold:requests_running":  1,
				"strata:live_tok_s":            1,
			},
			want: "strata",
		},
	}
	for _, tt := range tests {
		if got := DetectEngine(tt.m); got != tt.want {
			t.Errorf("%s: DetectEngine = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestSummarizeStrata(t *testing.T) {
	raw := `
# TYPE vllm:num_requests_running gauge
vllm:num_requests_running 2
vllm:num_requests_waiting 1
vllm:kv_cache_usage_perc 0.45
vllm:prompt_tokens_total 2048
vllm:generation_tokens_total 512
vllm:prefix_cache_queries_total 100
vllm:prefix_cache_hits_total 80
vllm:spec_decode_num_draft_tokens_total 0
vllm:spec_decode_num_accepted_tokens_total 0
vllm:num_preemptions_total 3
strata:live_tok_s 78.5
strata:live_prefill_tok_s_mean 1250.25
strata:engine_max_context 131072
strata:last_hit_rate 0.92
strata:last_decode_tok_s 80.0
strata:live_state 1
strata:live_slots 4
strata:totals_prompt_seconds_total 1.6
strata:totals_decode_seconds_total 6.5
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.Engine != "strata" {
		t.Fatalf("Engine = %q, want strata", s.Engine)
	}
	if s.RequestsRunning != 2 || s.RequestsWaiting != 1 || math.Abs(s.KVCacheUsage-0.45) > 1e-9 {
		t.Errorf("req/kv run=%g wait=%g kv=%g", s.RequestsRunning, s.RequestsWaiting, s.KVCacheUsage)
	}
	if s.PromptTokens != 2048 || s.GenerationTokens != 512 || s.Preemptions != 3 {
		t.Errorf("totals prompt=%g gen=%g preempt=%g", s.PromptTokens, s.GenerationTokens, s.Preemptions)
	}
	if s.LiveDecodeTokS == nil || *s.LiveDecodeTokS != 78.5 {
		t.Errorf("LiveDecodeTokS = %v, want 78.5", s.LiveDecodeTokS)
	}
	if s.LivePrefillTokS == nil || *s.LivePrefillTokS != 1250.25 {
		t.Errorf("LivePrefillTokS = %v, want 1250.25", s.LivePrefillTokS)
	}
	if s.KVCacheMaxTokens == nil || *s.KVCacheMaxTokens != 131072 {
		t.Errorf("KVCacheMaxTokens = %v, want 131072", s.KVCacheMaxTokens)
	}
	if s.ExpertCacheHitRate == nil || math.Abs(*s.ExpertCacheHitRate-0.92) > 1e-9 {
		t.Errorf("ExpertCacheHitRate = %v, want 0.92", s.ExpertCacheHitRate)
	}
	if s.Speculation {
		t.Errorf("Speculation = true for zero draft counters, want false")
	}

	// Absent live rate stays nil.
	delete(m, MetricStrataLiveTokS)
	s2 := Summarize(m)
	if s2.LiveDecodeTokS != nil {
		t.Errorf("LiveDecodeTokS = %v when absent, want nil", *s2.LiveDecodeTokS)
	}

	// Non-zero draft counters enable speculation.
	m[MetricSpecDraftTokens] = 10
	m[MetricSpecAcceptedToken] = 7
	s3 := Summarize(m)
	if !s3.Speculation || math.Abs(s3.SpecAcceptRate-0.7) > 1e-9 {
		t.Errorf("speculation=%v rate=%g, want true and 0.7", s3.Speculation, s3.SpecAcceptRate)
	}
}

func TestSummarizeTensorFold(t *testing.T) {
	raw := `
tensorfold:requests_running 2
tensorfold:requests_waiting 3
tensorfold:generation_tokens_running 45
tensorfold:prompt_tokens_total 1500
tensorfold:generation_tokens_total 300
tensorfold:kv_cache_usage_ratio{pool="main"} 0.35
tensorfold:kv_cache_usage_ratio{pool="aux"} 0.72
tensorfold:kv_cache_usage_perc{stream="0"} 0.99
tensorfold:mtp_drafted_total 100
tensorfold:mtp_accepted_total 75
tensorfold:spec_decode_num_draft_tokens_total 100
tensorfold:spec_decode_num_accepted_tokens_total 75
tensorfold:decode_rounds_total 180
tensorfold:preemptions_total 2
tensorfold:client_disconnections_total 4
tensorfold:device_memory_bytes 17179869184
tensorfold:device_memory_peak_bytes 21474836480
tensorfold:time_to_first_token_seconds_bucket{le="0.1"} 2
tensorfold:time_to_first_token_seconds_bucket{le="0.5"} 4
tensorfold:time_to_first_token_seconds_bucket{le="+Inf"} 4
tensorfold:time_to_first_token_seconds_sum 0.8
tensorfold:time_to_first_token_seconds_count 4
tensorfold:request_time_per_output_token_seconds_bucket{le="0.02"} 5
tensorfold:request_time_per_output_token_seconds_bucket{le="0.05"} 10
tensorfold:request_time_per_output_token_seconds_bucket{le="+Inf"} 10
tensorfold:request_time_per_output_token_seconds_sum 0.25
tensorfold:request_time_per_output_token_seconds_count 10
tensorfold:request_latency_seconds_bucket{le="1.0"} 1
tensorfold:request_latency_seconds_bucket{le="2.0"} 2
tensorfold:request_latency_seconds_bucket{le="+Inf"} 2
tensorfold:request_latency_seconds_sum 2.4
tensorfold:request_latency_seconds_count 2
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.Engine != "tensorfold" {
		t.Fatalf("Engine = %q, want tensorfold", s.Engine)
	}
	if s.RequestsRunning != 2 || s.RequestsWaiting != 3 {
		t.Errorf("req run=%g wait=%g, want 2/3", s.RequestsRunning, s.RequestsWaiting)
	}
	if math.Abs(s.KVCacheUsage-0.72) > 1e-9 {
		t.Errorf("KVCacheUsage = %g, want 0.72 (max of ratio, ignoring perc)", s.KVCacheUsage)
	}
	if s.PromptTokens != 1500 || s.GenerationTokens != 345 {
		t.Errorf("tokens prompt=%g gen=%g, want 1500/345 (300+45)", s.PromptTokens, s.GenerationTokens)
	}
	if !s.Speculation || s.SpecDraftTokens != 100 || s.SpecAcceptedTokens != 75 || math.Abs(s.SpecAcceptRate-0.75) > 1e-9 {
		t.Errorf("spec on=%v draft=%g acc=%g rate=%g", s.Speculation, s.SpecDraftTokens, s.SpecAcceptedTokens, s.SpecAcceptRate)
	}
	if s.DecodeSteps == nil || *s.DecodeSteps != 180 || s.Preemptions != 2 {
		t.Errorf("decode=%v preempt=%g, want 180/2", s.DecodeSteps, s.Preemptions)
	}
	if s.ClientDisconnects == nil || *s.ClientDisconnects != 4 {
		t.Errorf("ClientDisconnects = %v, want 4", s.ClientDisconnects)
	}
	if s.DeviceMemoryBytes == nil || *s.DeviceMemoryBytes != 17179869184 {
		t.Errorf("DeviceMemoryBytes = %v", s.DeviceMemoryBytes)
	}
	if s.DeviceMemoryPeakBytes == nil || *s.DeviceMemoryPeakBytes != 21474836480 {
		t.Errorf("DeviceMemoryPeakBytes = %v", s.DeviceMemoryPeakBytes)
	}
	if s.TTFT == nil || s.TTFT.P50 != 0.1 || s.TTFT.P95 != 0.5 || math.Abs(s.TTFT.Mean-0.2) > 1e-9 || s.TTFT.Count != 4 {
		t.Errorf("TTFT = %+v, want p50=0.1 p95=0.5 mean=0.2 count=4", s.TTFT)
	}
	if s.ITL == nil || s.ITL.P50 != 0.02 || s.ITL.P95 != 0.05 || math.Abs(s.ITL.Mean-0.025) > 1e-9 || s.ITL.Count != 10 {
		t.Errorf("ITL = %+v, want p50=0.02 p95=0.05 mean=0.025 count=10", s.ITL)
	}
	if s.E2E == nil || s.E2E.P50 != 1.0 || s.E2E.P95 != 2.0 || math.Abs(s.E2E.Mean-1.2) > 1e-9 || s.E2E.Count != 2 {
		t.Errorf("E2E = %+v, want p50=1.0 p95=2.0 mean=1.2 count=2", s.E2E)
	}
}

func TestSummarizeTensorFoldFallbacksAndZeroSpec(t *testing.T) {
	raw := `
tensorfold:num_requests_running 1
tensorfold:num_requests_waiting 2
tensorfold:kv_cache_usage_perc{stream="0"} 0.3
tensorfold:kv_cache_usage_perc{stream="1"} 0.55
tensorfold:generation_tokens_running 12
tensorfold:mtp_drafted_total 0
tensorfold:mtp_accepted_total 0
tensorfold:e2e_request_latency_seconds_bucket{le="0.5"} 1
tensorfold:e2e_request_latency_seconds_bucket{le="+Inf"} 1
tensorfold:e2e_request_latency_seconds_sum 0.4
tensorfold:e2e_request_latency_seconds_count 1
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.RequestsRunning != 1 || s.RequestsWaiting != 2 {
		t.Errorf("fallback req run=%g wait=%g, want 1/2", s.RequestsRunning, s.RequestsWaiting)
	}
	if math.Abs(s.KVCacheUsage-0.55) > 1e-9 {
		t.Errorf("fallback kv=%g, want 0.55", s.KVCacheUsage)
	}
	if s.GenerationTokens != 12 {
		t.Errorf("gen=%g, want 12 (running only)", s.GenerationTokens)
	}
	if s.Speculation {
		t.Errorf("Speculation = true for zero mtp counters, want false")
	}
	if s.E2E == nil || s.E2E.P50 != 0.5 || math.Abs(s.E2E.Mean-0.4) > 1e-9 || s.E2E.Count != 1 {
		t.Errorf("fallback E2E = %+v", s.E2E)
	}
}
