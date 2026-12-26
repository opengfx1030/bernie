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
