package vllm

import (
	"math"
	"testing"
)

func TestSummarizeHix2(t *testing.T) {
	raw := `
# TYPE vllm:num_requests_running gauge
vllm:num_requests_running 2
# TYPE vllm:num_requests_waiting gauge
vllm:num_requests_waiting 1
# TYPE vllm:kv_cache_usage_perc gauge
vllm:kv_cache_usage_perc 0.25
# TYPE vllm:prompt_tokens_total counter
vllm:prompt_tokens_total 1000
# TYPE vllm:prompt_tokens_cached_total counter
vllm:prompt_tokens_cached_total 400
# TYPE vllm:request_success_total counter
vllm:request_success_total 10
# TYPE hix2_requests_active gauge
hix2_requests_active 2
# TYPE hix2_requests_waiting gauge
hix2_requests_waiting 1
# TYPE hix2_tp_world_size gauge
hix2_tp_world_size 4
# TYPE hix2_kv_blocks_free gauge
hix2_kv_blocks_free 75
# TYPE hix2_kv_blocks_total gauge
hix2_kv_blocks_total 100
# TYPE hix2_requests_completed_total counter
hix2_requests_completed_total 10
# TYPE hix2_requests_cancelled_total counter
hix2_requests_cancelled_total 2
# TYPE hix2_requests_preempted_total counter
hix2_requests_preempted_total 1
# TYPE hix2_radix_hits_total counter
hix2_radix_hits_total 5
# TYPE hix2_radix_blocks_evicted_total counter
hix2_radix_blocks_evicted_total 3
# TYPE hix2_prefill_tokens_saved_total counter
hix2_prefill_tokens_saved_total 400
# TYPE hix2_prefill_tokens_computed_total counter
hix2_prefill_tokens_computed_total 600
# TYPE hix2_decode_steps_total counter
hix2_decode_steps_total 512
# TYPE hix2_spec_steps_total counter
hix2_spec_steps_total 10
# TYPE hix2_spec_proposed_total counter
hix2_spec_proposed_total 20
# TYPE hix2_spec_accepted_total counter
hix2_spec_accepted_total 15
# TYPE hix2_spec_accept_rate gauge
hix2_spec_accept_rate 0.75
# TYPE hix2_spec_tokens_per_step gauge
hix2_spec_tokens_per_step 2.5
# TYPE hix2_connections_active gauge
hix2_connections_active 4
# TYPE hix2_megakernel_steps_total counter
hix2_megakernel_steps_total 300
# TYPE hix2_ragged_steps_total counter
hix2_ragged_steps_total 12
# TYPE hix2_vision_calls_total counter
hix2_vision_calls_total 7
# TYPE hix2_vcn_decodes_total counter
hix2_vcn_decodes_total 5
# TYPE hix2_http_errors_total counter
hix2_http_errors_total{code="422"} 2
hix2_http_errors_total{code="500"} 1
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.Engine != "hix2" {
		t.Fatalf("Engine = %q, want hix2", s.Engine)
	}
	if s.GenerationTokens != 512 || s.PromptTokens != 1000 || s.PromptTokensCached != 400 {
		t.Errorf("tokens gen=%g prompt=%g cached=%g", s.GenerationTokens, s.PromptTokens, s.PromptTokensCached)
	}
	if !s.PrefixCache || math.Abs(s.PrefixCacheHitRate-0.4) > 1e-9 {
		t.Errorf("prefix cache=%v rate=%g", s.PrefixCache, s.PrefixCacheHitRate)
	}
	if !s.Speculation || math.Abs(s.SpecAcceptRate-0.75) > 1e-9 || s.SpecMeanAcceptLen != 2.5 {
		t.Errorf("spec on=%v rate=%g mean=%g", s.Speculation, s.SpecAcceptRate, s.SpecMeanAcceptLen)
	}
	if s.KVBlocksFree == nil || *s.KVBlocksFree != 75 || s.KVBlocksTotal == nil || *s.KVBlocksTotal != 100 {
		t.Errorf("kv blocks free=%v total=%v", s.KVBlocksFree, s.KVBlocksTotal)
	}
	if s.RadixHits == nil || *s.RadixHits != 5 || s.PrefixEvictions == nil || *s.PrefixEvictions != 3 {
		t.Errorf("radix=%v evicted=%v", s.RadixHits, s.PrefixEvictions)
	}
	if s.TPWorldSize == nil || *s.TPWorldSize != 4 || s.Preemptions != 1 {
		t.Errorf("tp=%v preempt=%g", s.TPWorldSize, s.Preemptions)
	}
	if s.FinishedByReason["stop"] != 10 || s.FinishedByReason["abort"] != 2 {
		t.Errorf("finished=%v", s.FinishedByReason)
	}
	if s.ActiveConnections == nil || *s.ActiveConnections != 4 || s.DecodeSteps == nil || *s.DecodeSteps != 512 {
		t.Errorf("conn=%v dec=%v", s.ActiveConnections, s.DecodeSteps)
	}
	if s.MegakernelSteps == nil || *s.MegakernelSteps != 300 || s.RaggedSteps == nil || *s.RaggedSteps != 12 {
		t.Errorf("mega=%v ragged=%v", s.MegakernelSteps, s.RaggedSteps)
	}
	if s.VisionCalls == nil || *s.VisionCalls != 7 || s.VCNDecodes == nil || *s.VCNDecodes != 5 || s.HTTPErrors == nil || *s.HTTPErrors != 3 {
		t.Errorf("vision=%v vcn=%v err=%v", s.VisionCalls, s.VCNDecodes, s.HTTPErrors)
	}
}

func TestSummarizeHix2Par1Snapshot(t *testing.T) {
	t.Run("zero values", func(t *testing.T) {
		raw := `
vllm:num_requests_running 1
vllm:kv_cache_usage_perc 0.291667
vllm:prompt_tokens_total 470459
hix2_requests_active 1
hix2_requests_waiting 0
hix2_connections_active 2
hix2_tp_world_size 1
hix2_kv_blocks_free 13184
hix2_kv_blocks_total 18432
hix2_decode_steps_total 1567
hix2_prefill_tokens_computed_total 468411
hix2_kfd_evicted_ms 0
hix2_moe_offload_vram_mb 0
hix2_moe_offload_hits_total 0
hix2_moe_offload_misses_total 0
hix2_spec_suffix_hit_rate 0.000000
`
		m, err := ParseMetrics([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := DetectEngine(m); got != "hix2" {
			t.Fatalf("DetectEngine = %q, want hix2", got)
		}
		s := Summarize(m)
		if s.Engine != "hix2" {
			t.Fatalf("Engine = %q, want hix2", s.Engine)
		}
		if s.RequestsRunning != 1 || s.RequestsWaiting != 0 || s.PromptTokens != 470459 || s.GenerationTokens != 1567 {
			t.Errorf("req run=%g wait=%g prompt=%g gen=%g", s.RequestsRunning, s.RequestsWaiting, s.PromptTokens, s.GenerationTokens)
		}
		if math.Abs(s.KVCacheUsage-0.291667) > 1e-9 {
			t.Errorf("KVCacheUsage = %g, want 0.291667", s.KVCacheUsage)
		}
		if s.ActiveConnections == nil || *s.ActiveConnections != 2 || s.TPWorldSize == nil || *s.TPWorldSize != 1 {
			t.Errorf("conn=%v tp=%v", s.ActiveConnections, s.TPWorldSize)
		}
		if s.KVBlocksFree == nil || *s.KVBlocksFree != 13184 || s.KVBlocksTotal == nil || *s.KVBlocksTotal != 18432 {
			t.Errorf("kv blocks free=%v total=%v", s.KVBlocksFree, s.KVBlocksTotal)
		}
		if s.DecodeSteps == nil || *s.DecodeSteps != 1567 {
			t.Errorf("decode steps=%v", s.DecodeSteps)
		}
		if s.KFDEvictedMS == nil || *s.KFDEvictedMS != 0 {
			t.Errorf("kfd_evicted_ms = %v, want 0", s.KFDEvictedMS)
		}
		if s.MoEOffloadVRAMMB == nil || *s.MoEOffloadVRAMMB != 0 {
			t.Errorf("moe_offload_vram_mb = %v, want 0", s.MoEOffloadVRAMMB)
		}
		if s.MoEOffloadHits == nil || *s.MoEOffloadHits != 0 {
			t.Errorf("moe_offload_hits_total = %v, want 0", s.MoEOffloadHits)
		}
		if s.MoEOffloadMisses == nil || *s.MoEOffloadMisses != 0 {
			t.Errorf("moe_offload_misses_total = %v, want 0", s.MoEOffloadMisses)
		}
		if s.SpecSuffixHitRate == nil || *s.SpecSuffixHitRate != 0 {
			t.Errorf("spec_suffix_hit_rate = %v, want 0", s.SpecSuffixHitRate)
		}
	})

	t.Run("nonzero values", func(t *testing.T) {
		raw := `
hix2_requests_active 1
hix2_kfd_evicted_ms 42.5
hix2_moe_offload_vram_mb 2048
hix2_moe_offload_hits_total 120
hix2_moe_offload_misses_total 15
hix2_spec_suffix_hit_rate 0.375
`
		m, err := ParseMetrics([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got := DetectEngine(m); got != "hix2" {
			t.Fatalf("DetectEngine = %q, want hix2", got)
		}
		s := Summarize(m)
		if s.KFDEvictedMS == nil || *s.KFDEvictedMS != 42.5 {
			t.Errorf("kfd_evicted_ms = %v, want 42.5", s.KFDEvictedMS)
		}
		if s.MoEOffloadVRAMMB == nil || *s.MoEOffloadVRAMMB != 2048 {
			t.Errorf("moe_offload_vram_mb = %v, want 2048", s.MoEOffloadVRAMMB)
		}
		if s.MoEOffloadHits == nil || *s.MoEOffloadHits != 120 {
			t.Errorf("moe_offload_hits_total = %v, want 120", s.MoEOffloadHits)
		}
		if s.MoEOffloadMisses == nil || *s.MoEOffloadMisses != 15 {
			t.Errorf("moe_offload_misses_total = %v, want 15", s.MoEOffloadMisses)
		}
		if s.SpecSuffixHitRate == nil || math.Abs(*s.SpecSuffixHitRate-0.375) > 1e-9 {
			t.Errorf("spec_suffix_hit_rate = %v, want 0.375", s.SpecSuffixHitRate)
		}
	})
}

func TestSummarizeRadiance(t *testing.T) {
	raw := `
vllm:num_requests_running{model_name="m",engine="0"} 1
vllm:num_requests_waiting{model_name="m",engine="0"} 0
vllm:kv_cache_usage_perc{model_name="m",engine="0"} 0.5
vllm:prompt_tokens_total{model_name="m",engine="0"} 200
vllm:generation_tokens_total{model_name="m",engine="0"} 50
vllm:prefix_cache_queries_total{model_name="m",engine="0"} 200
vllm:prefix_cache_hits_total{model_name="m",engine="0"} 80
radiance:prefill_tokens_total{model_name="m",engine="0"} 1200
radiance:decode_tokens_total{model_name="m",engine="0"} 340
radiance:prefill_tokens_per_second{model_name="m",engine="0"} 950.5
radiance:decode_tokens_per_second{model_name="m",engine="0"} 62.25
radiance:decode_step_seconds_best{model_name="m",engine="0"} 0.015
radiance:decode_step_seconds_recent{model_name="m",engine="0"} 0.020
radiance:draft_tokens_total{model_name="m",engine="0"} 40
radiance:draft_accepted_total{model_name="m",engine="0"} 30
radiance:draft_acceptance_ratio{model_name="m",engine="0"} 0.75
radiance:linear_prefix_cache_hit_rate{model_name="m",engine="0"} 0.6
radiance:prefix_cache_evictions_total{model_name="m",engine="0"} 4
radiance:engine_steps_total{model_name="m",engine="0"} 90
radiance:engine_steps_prefill_total{model_name="m",engine="0"} 10
radiance:engine_steps_mixed_total{model_name="m",engine="0"} 20
radiance:engine_steps_decode_total{model_name="m",engine="0"} 60
radiance:kv_cache_max_tokens{model_name="m",engine="0"} 65536
radiance:draft_depth_adaptive{model_name="m",engine="0"} 3.5
radiance:sched_oldest_wait_seconds{model_name="m",engine="0"} 0.42
radiance:http_queue_depth{model_name="m",engine="0"} 3
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.Engine != "radiance" {
		t.Fatalf("Engine = %q, want radiance", s.Engine)
	}
	if s.GenerationTokens != 340 || s.PromptTokens != 1200 || s.PromptTokensCached != 80 {
		t.Errorf("tokens gen=%g prompt=%g cached=%g", s.GenerationTokens, s.PromptTokens, s.PromptTokensCached)
	}
	if s.LiveDecodeTokS == nil || *s.LiveDecodeTokS != 62.25 || s.LivePrefillTokS == nil || *s.LivePrefillTokS != 950.5 {
		t.Errorf("live rates dec=%v pre=%v", s.LiveDecodeTokS, s.LivePrefillTokS)
	}
	if s.DecodeStepBestMS == nil || *s.DecodeStepBestMS != 15 || s.DecodeStepRecentMS == nil || *s.DecodeStepRecentMS != 20 {
		t.Errorf("step ms best=%v recent=%v", s.DecodeStepBestMS, s.DecodeStepRecentMS)
	}
	if !s.Speculation || math.Abs(s.SpecAcceptRate-0.75) > 1e-9 {
		t.Errorf("spec=%v rate=%g", s.Speculation, s.SpecAcceptRate)
	}
	if s.LinearPrefixHitRate == nil || *s.LinearPrefixHitRate != 0.6 || s.PrefixEvictions == nil || *s.PrefixEvictions != 4 {
		t.Errorf("linear=%v evict=%v", s.LinearPrefixHitRate, s.PrefixEvictions)
	}
	if s.EngineSteps == nil || *s.EngineSteps != 90 || s.PrefillSteps == nil || *s.PrefillSteps != 10 || s.MixedSteps == nil || *s.MixedSteps != 20 || s.DecodeSteps == nil || *s.DecodeSteps != 60 {
		t.Errorf("steps=%v/%v/%v/%v", s.EngineSteps, s.PrefillSteps, s.MixedSteps, s.DecodeSteps)
	}
	if s.KVCacheMaxTokens == nil || *s.KVCacheMaxTokens != 65536 || s.DraftDepthAdaptive == nil || *s.DraftDepthAdaptive != 3.5 || s.OldestWaitS == nil || *s.OldestWaitS != 0.42 || s.ActiveConnections == nil || *s.ActiveConnections != 3 {
		t.Errorf("rad extras kv=%v depth=%v wait=%v q=%v", s.KVCacheMaxTokens, s.DraftDepthAdaptive, s.OldestWaitS, s.ActiveConnections)
	}
}

func TestSummarizeLlamaCpp(t *testing.T) {
	raw := `
llamacpp:requests_processing 1
llamacpp:requests_deferred 2
llamacpp:prompt_tokens_total 500
llamacpp:prompt_tokens_cached_total 100
llamacpp:tokens_predicted_total 250
llamacpp:prompt_tokens_seconds 400
llamacpp:predicted_tokens_seconds 45
llamacpp:spec_decode_num_drafts_total 10
llamacpp:spec_decode_num_draft_tokens_total 40
llamacpp:spec_decode_num_accepted_tokens_total 20
`
	m, err := ParseMetrics([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(m)
	if s.Engine != "llama.cpp" {
		t.Fatalf("Engine = %q, want llama.cpp", s.Engine)
	}
	if s.RequestsRunning != 1 || s.RequestsWaiting != 2 {
		t.Errorf("req run=%g wait=%g", s.RequestsRunning, s.RequestsWaiting)
	}
	if s.PromptTokens != 500 || s.PromptTokensCached != 100 || s.GenerationTokens != 250 {
		t.Errorf("tokens=%g/%g/%g", s.PromptTokens, s.PromptTokensCached, s.GenerationTokens)
	}
	if !s.PrefixCache || math.Abs(s.PrefixCacheHitRate-0.2) > 1e-9 {
		t.Errorf("prefix=%v rate=%g", s.PrefixCache, s.PrefixCacheHitRate)
	}
	if !s.Speculation || math.Abs(s.SpecAcceptRate-0.5) > 1e-9 || s.SpecMeanAcceptLen != 3 {
		t.Errorf("spec=%v rate=%g len=%g", s.Speculation, s.SpecAcceptRate, s.SpecMeanAcceptLen)
	}
}
