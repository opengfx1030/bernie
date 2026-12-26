package vllm

import "strings"

// Engine metric names for hix2, radiance and llama.cpp.
// hix2 and radiance are checked before vllm because both also emit vllm:*
// compatibility metrics.
const (
	// hix2 gauges and counters (src/server/openai_anthropic.zig).
	MetricHix2RequestsActive        = "hix2_requests_active"
	MetricHix2RequestsWaiting       = "hix2_requests_waiting"
	MetricHix2ConnectionsActive     = "hix2_connections_active"
	MetricHix2TPWorldSize           = "hix2_tp_world_size"
	MetricHix2KVBlocksFree          = "hix2_kv_blocks_free"
	MetricHix2KVBlocksTotal         = "hix2_kv_blocks_total"
	MetricHix2RequestsCompleted     = "hix2_requests_completed_total"
	MetricHix2RequestsCancelled     = "hix2_requests_cancelled_total"
	MetricHix2RequestsPreempted     = "hix2_requests_preempted_total"
	MetricHix2RadixHits             = "hix2_radix_hits_total"
	MetricHix2RadixBlocksEvicted    = "hix2_radix_blocks_evicted_total"
	MetricHix2PrefillTokensSaved    = "hix2_prefill_tokens_saved_total"
	MetricHix2PrefillTokensComputed = "hix2_prefill_tokens_computed_total"
	MetricHix2DecodeSteps           = "hix2_decode_steps_total"
	MetricHix2SpecSteps             = "hix2_spec_steps_total"
	MetricHix2SpecProposed          = "hix2_spec_proposed_total"
	MetricHix2SpecAccepted          = "hix2_spec_accepted_total"
	MetricHix2SpecAcceptRate        = "hix2_spec_accept_rate"
	MetricHix2SpecTokensPerStep     = "hix2_spec_tokens_per_step"
	MetricHix2MegakernelSteps       = "hix2_megakernel_steps_total"
	MetricHix2RaggedSteps           = "hix2_ragged_steps_total"
	MetricHix2VisionCalls           = "hix2_vision_calls_total"
	MetricHix2VCNDecodes            = "hix2_vcn_decodes_total"
	MetricHix2HTTPErrors            = "hix2_http_errors_total"
	MetricHix2KFDEvictedMS          = "hix2_kfd_evicted_ms"
	MetricHix2MoEOffloadVRAMMB      = "hix2_moe_offload_vram_mb"
	MetricHix2MoEOffloadHits        = "hix2_moe_offload_hits_total"
	MetricHix2MoEOffloadMisses      = "hix2_moe_offload_misses_total"
	MetricHix2SpecSuffixHitRate     = "hix2_spec_suffix_hit_rate"

	// radiance gauges and counters (core/server/metrics.cpp).
	MetricRadiancePrefillTPS          = "radiance:prefill_tokens_per_second"
	MetricRadianceDecodeTPS           = "radiance:decode_tokens_per_second"
	MetricRadiancePrefillTokens       = "radiance:prefill_tokens_total"
	MetricRadianceDecodeTokens        = "radiance:decode_tokens_total"
	MetricRadianceDecodeStepBest      = "radiance:decode_step_seconds_best"
	MetricRadianceDecodeStepRecent    = "radiance:decode_step_seconds_recent"
	MetricRadianceDraftTokens         = "radiance:draft_tokens_total"
	MetricRadianceDraftAccepted       = "radiance:draft_accepted_total"
	MetricRadianceDraftAcceptRatio    = "radiance:draft_acceptance_ratio"
	MetricRadianceLinearPrefixHitRate = "radiance:linear_prefix_cache_hit_rate"
	MetricRadianceAttnCachedTokens    = "radiance:attn_cached_tokens_total"
	MetricRadianceLinearCachedTokens  = "radiance:linear_cached_tokens_total"
	MetricRadiancePrefixEvictions     = "radiance:prefix_cache_evictions_total"
	MetricRadianceKVCacheMaxTokens    = "radiance:kv_cache_max_tokens"
	MetricRadianceEngineSteps         = "radiance:engine_steps_total"
	MetricRadiancePrefillSteps        = "radiance:engine_steps_prefill_total"
	MetricRadianceMixedSteps          = "radiance:engine_steps_mixed_total"
	MetricRadianceDecodeSteps         = "radiance:engine_steps_decode_total"
	MetricRadianceDraftDepthAdaptive  = "radiance:draft_depth_adaptive"
	MetricRadianceOldestWait          = "radiance:sched_oldest_wait_seconds"
	MetricRadianceHTTPQueueDepth      = "radiance:http_queue_depth"

	// llama.cpp gauges and counters (tools/server/server-task.cpp).
	MetricLlamaRequestsProcessing  = "llamacpp:requests_processing"
	MetricLlamaRequestsDeferred    = "llamacpp:requests_deferred"
	MetricLlamaPromptTokens        = "llamacpp:prompt_tokens_total"
	MetricLlamaPromptTokensCached  = "llamacpp:prompt_tokens_cached_total"
	MetricLlamaTokensPredicted     = "llamacpp:tokens_predicted_total"
	MetricLlamaPromptTokensPerSec  = "llamacpp:prompt_tokens_seconds"
	MetricLlamaPredictTokensPerSec = "llamacpp:predicted_tokens_seconds"
	MetricLlamaSpecDrafts          = "llamacpp:spec_decode_num_drafts_total"
	MetricLlamaSpecDraftTokens     = "llamacpp:spec_decode_num_draft_tokens_total"
	MetricLlamaSpecAcceptedTokens  = "llamacpp:spec_decode_num_accepted_tokens_total"
)

// DetectEngine identifies which inference engine produced parsed Prometheus
// samples. Engine-specific prefixes are tested before vllm because those
// engines also emit vllm:* compatibility metrics.
func DetectEngine(m map[string]float64) string {
	hasHix2, hasRad, hasStrata, hasTF, hasLlama, hasVLLM := false, false, false, false, false, false
	for k := range m {
		name := metricName(k)
		switch {
		case strings.HasPrefix(name, "hix2_"):
			hasHix2 = true
		case strings.HasPrefix(name, "radiance:"):
			hasRad = true
		case strings.HasPrefix(name, "strata:"):
			hasStrata = true
		case strings.HasPrefix(name, "tensorfold:"):
			hasTF = true
		case strings.HasPrefix(name, "llamacpp:"):
			hasLlama = true
		case strings.HasPrefix(name, "vllm:"):
			hasVLLM = true
		}
	}
	switch {
	case hasHix2:
		return "hix2"
	case hasRad:
		return "radiance"
	case hasStrata:
		return "strata"
	case hasTF:
		return "tensorfold"
	case hasLlama:
		return "llama.cpp"
	case hasVLLM:
		return "vllm"
	default:
		return ""
	}
}

func floatPtr(v float64) *float64 { return &v }

func sumPtr(m map[string]float64, name string) *float64 {
	if _, ok := Max(m, name); !ok {
		return nil
	}
	return floatPtr(Sum(m, name))
}

func enrichEngineStats(s *Stats, m map[string]float64) {
	s.Engine = DetectEngine(m)
	switch s.Engine {
	case "radiance":
		enrichRadiance(s, m)
	case "hix2":
		enrichHix2(s, m)
	case "strata":
		enrichStrata(s, m)
	case "tensorfold":
		enrichTensorFold(s, m)
	case "llama.cpp":
		enrichLlama(s, m)
	}
}

func enrichRadiance(s *Stats, m map[string]float64) {
	// Prefer per-step exact totals over request-end vllm:* counters.
	if hasAny(m, MetricRadianceDecodeTokens) {
		s.GenerationTokens = Sum(m, MetricRadianceDecodeTokens)
	}
	if hasAny(m, MetricRadiancePrefillTokens) {
		s.PromptTokens = Sum(m, MetricRadiancePrefillTokens)
	}
	s.LiveDecodeTokS = sumPtr(m, MetricRadianceDecodeTPS)
	s.LivePrefillTokS = sumPtr(m, MetricRadiancePrefillTPS)
	if v, ok := Max(m, MetricRadianceDecodeStepBest); ok && v > 0 {
		s.DecodeStepBestMS = floatPtr(v * 1000)
	}
	if v, ok := Max(m, MetricRadianceDecodeStepRecent); ok && v > 0 {
		s.DecodeStepRecentMS = floatPtr(v * 1000)
	}
	if !s.Speculation && hasAny(m, MetricRadianceDraftTokens, MetricRadianceDraftAccepted, MetricRadianceDraftAcceptRatio) {
		drafts := Sum(m, MetricRadianceDraftTokens)
		accepted := Sum(m, MetricRadianceDraftAccepted)
		ratio := Sum(m, MetricRadianceDraftAcceptRatio)
		s.SpecDraftTokens = drafts
		s.SpecAcceptedTokens = accepted
		if drafts > 0 {
			s.SpecAcceptRate = accepted / drafts
			s.Speculation = true
		} else if ratio > 0 {
			s.SpecAcceptRate = ratio
			s.Speculation = true
		}
	}
	if s.PromptTokensCached == 0 {
		if hasAny(m, MetricPrefixCacheHits) {
			s.PromptTokensCached = Sum(m, MetricPrefixCacheHits)
		} else if hasAny(m, MetricRadianceAttnCachedTokens, MetricRadianceLinearCachedTokens) {
			s.PromptTokensCached = Sum(m, MetricRadianceAttnCachedTokens) + Sum(m, MetricRadianceLinearCachedTokens)
		}
	}
	s.LinearPrefixHitRate = sumPtr(m, MetricRadianceLinearPrefixHitRate)
	s.PrefixEvictions = sumPtr(m, MetricRadiancePrefixEvictions)
	s.EngineSteps = sumPtr(m, MetricRadianceEngineSteps)
	s.PrefillSteps = sumPtr(m, MetricRadiancePrefillSteps)
	s.MixedSteps = sumPtr(m, MetricRadianceMixedSteps)
	s.DecodeSteps = sumPtr(m, MetricRadianceDecodeSteps)
	s.KVCacheMaxTokens = sumPtr(m, MetricRadianceKVCacheMaxTokens)
	s.DraftDepthAdaptive = sumPtr(m, MetricRadianceDraftDepthAdaptive)
	s.OldestWaitS = sumPtr(m, MetricRadianceOldestWait)
	s.ActiveConnections = sumPtr(m, MetricRadianceHTTPQueueDepth)
}

func enrichHix2(s *Stats, m map[string]float64) {
	if !hasAny(m, MetricRequestsRunning) && hasAny(m, MetricHix2RequestsActive) {
		s.RequestsRunning = Sum(m, MetricHix2RequestsActive)
	}
	if !hasAny(m, MetricRequestsWaiting) && hasAny(m, MetricHix2RequestsWaiting) {
		s.RequestsWaiting = Sum(m, MetricHix2RequestsWaiting)
	}
	if free, ok := Max(m, MetricHix2KVBlocksFree); ok {
		s.KVBlocksFree = floatPtr(free)
	}
	if total, ok := Max(m, MetricHix2KVBlocksTotal); ok {
		s.KVBlocksTotal = floatPtr(total)
		if !hasAny(m, MetricKVCacheUsage, MetricKVCacheUsageOld) && total > 0 && s.KVBlocksFree != nil {
			s.KVCacheUsage = (total - *s.KVBlocksFree) / total
		}
	}
	if !hasAny(m, MetricGenerationTokens) && hasAny(m, MetricHix2DecodeSteps) {
		// hix2 increments total_decode_steps per committed token.
		s.GenerationTokens = Sum(m, MetricHix2DecodeSteps)
	}
	saved := Sum(m, MetricHix2PrefillTokensSaved)
	computed := Sum(m, MetricHix2PrefillTokensComputed)
	if !hasAny(m, MetricPromptTokens) && hasAny(m, MetricHix2PrefillTokensSaved, MetricHix2PrefillTokensComputed) {
		s.PromptTokens = computed + saved
	}
	if !hasAny(m, MetricPromptTokensCached) && hasAny(m, MetricHix2PrefillTokensSaved) {
		s.PromptTokensCached = saved
	}
	if !s.PrefixCache && hasAny(m, MetricHix2PrefillTokensSaved, MetricHix2PrefillTokensComputed, MetricHix2RadixHits) {
		s.PrefixCache = true
		s.PrefixCacheQueries = computed + saved
		s.PrefixCacheHits = saved
		if s.PrefixCacheQueries > 0 {
			s.PrefixCacheHitRate = s.PrefixCacheHits / s.PrefixCacheQueries
		}
	}
	if !hasAny(m, MetricSpecDrafts) && hasAny(m, MetricHix2SpecSteps) {
		s.SpecDrafts = Sum(m, MetricHix2SpecSteps)
	}
	if !hasAny(m, MetricSpecDraftTokens) && hasAny(m, MetricHix2SpecProposed) {
		s.SpecDraftTokens = Sum(m, MetricHix2SpecProposed)
	}
	if !hasAny(m, MetricSpecAcceptedToken) && hasAny(m, MetricHix2SpecAccepted) {
		s.SpecAcceptedTokens = Sum(m, MetricHix2SpecAccepted)
	}
	if s.SpecDraftTokens > 0 {
		s.SpecAcceptRate = s.SpecAcceptedTokens / s.SpecDraftTokens
	} else if v, ok := Max(m, MetricHix2SpecAcceptRate); ok && v > 0 {
		s.SpecAcceptRate = v
	}
	if v, ok := Max(m, MetricHix2SpecTokensPerStep); ok && v > 0 {
		s.SpecMeanAcceptLen = v
	} else if s.SpecDrafts > 0 {
		s.SpecMeanAcceptLen = 1 + s.SpecAcceptedTokens/s.SpecDrafts
	}
	// hix2 always emits spec counters even at zero; only mark speculation on
	// once tokens are proposed or the compatibility acceptance gauge appears.
	s.Speculation = s.SpecDrafts > 0 || s.SpecDraftTokens > 0 || hasAny(m, "vllm:spec_decode_draft_acceptance_rate")
	if !hasAny(m, MetricNumPreemptions) && hasAny(m, MetricHix2RequestsPreempted) {
		s.Preemptions = Sum(m, MetricHix2RequestsPreempted)
	}
	if len(s.FinishedByReason) == 0 && hasAny(m, MetricHix2RequestsCompleted, MetricHix2RequestsCancelled) {
		s.FinishedByReason = map[string]float64{
			"stop":  Sum(m, MetricHix2RequestsCompleted),
			"abort": Sum(m, MetricHix2RequestsCancelled),
		}
	}
	s.RadixHits = sumPtr(m, MetricHix2RadixHits)
	s.PrefixEvictions = sumPtr(m, MetricHix2RadixBlocksEvicted)
	s.TPWorldSize = sumPtr(m, MetricHix2TPWorldSize)
	s.ActiveConnections = sumPtr(m, MetricHix2ConnectionsActive)
	s.DecodeSteps = sumPtr(m, MetricHix2DecodeSteps)
	s.MegakernelSteps = sumPtr(m, MetricHix2MegakernelSteps)
	s.RaggedSteps = sumPtr(m, MetricHix2RaggedSteps)
	s.VisionCalls = sumPtr(m, MetricHix2VisionCalls)
	s.VCNDecodes = sumPtr(m, MetricHix2VCNDecodes)
	s.HTTPErrors = sumPtr(m, MetricHix2HTTPErrors)
	s.KFDEvictedMS = sumPtr(m, MetricHix2KFDEvictedMS)
	s.MoEOffloadVRAMMB = sumPtr(m, MetricHix2MoEOffloadVRAMMB)
	s.MoEOffloadHits = sumPtr(m, MetricHix2MoEOffloadHits)
	s.MoEOffloadMisses = sumPtr(m, MetricHix2MoEOffloadMisses)
	s.SpecSuffixHitRate = sumPtr(m, MetricHix2SpecSuffixHitRate)
}

func enrichLlama(s *Stats, m map[string]float64) {
	if !hasAny(m, MetricRequestsRunning) && hasAny(m, MetricLlamaRequestsProcessing) {
		s.RequestsRunning = Sum(m, MetricLlamaRequestsProcessing)
	}
	if !hasAny(m, MetricRequestsWaiting) && hasAny(m, MetricLlamaRequestsDeferred) {
		s.RequestsWaiting = Sum(m, MetricLlamaRequestsDeferred)
	}
	if !hasAny(m, MetricPromptTokens) && hasAny(m, MetricLlamaPromptTokens) {
		s.PromptTokens = Sum(m, MetricLlamaPromptTokens)
	}
	if !hasAny(m, MetricPromptTokensCached) && hasAny(m, MetricLlamaPromptTokensCached) {
		s.PromptTokensCached = Sum(m, MetricLlamaPromptTokensCached)
	}
	if !hasAny(m, MetricGenerationTokens) && hasAny(m, MetricLlamaTokensPredicted) {
		s.GenerationTokens = Sum(m, MetricLlamaTokensPredicted)
	}
	s.LivePrefillTokS = sumPtr(m, MetricLlamaPromptTokensPerSec)
	s.LiveDecodeTokS = sumPtr(m, MetricLlamaPredictTokensPerSec)
	if !s.PrefixCache && hasAny(m, MetricLlamaPromptTokensCached) {
		s.PrefixCache = true
		s.PrefixCacheHits = Sum(m, MetricLlamaPromptTokensCached)
		s.PrefixCacheQueries = s.PromptTokens
		if s.PrefixCacheQueries > 0 {
			s.PrefixCacheHitRate = s.PrefixCacheHits / s.PrefixCacheQueries
		}
	}
	if !s.Speculation && hasAny(m, MetricLlamaSpecDrafts, MetricLlamaSpecDraftTokens, MetricLlamaSpecAcceptedTokens) {
		s.SpecDrafts = Sum(m, MetricLlamaSpecDrafts)
		s.SpecDraftTokens = Sum(m, MetricLlamaSpecDraftTokens)
		s.SpecAcceptedTokens = Sum(m, MetricLlamaSpecAcceptedTokens)
		if s.SpecDraftTokens > 0 {
			s.SpecAcceptRate = s.SpecAcceptedTokens / s.SpecDraftTokens
		}
		if s.SpecDrafts > 0 {
			s.SpecMeanAcceptLen = 1 + s.SpecAcceptedTokens/s.SpecDrafts
		}
		s.Speculation = s.SpecDrafts > 0 || s.SpecDraftTokens > 0
	}
}
