package vllm

// Engine metric names for strata (serve/prometheus.py) and tensorfold
// (zig/src/server/metrics.zig).
const (
	// strata gauges and counters.
	MetricStrataLiveTokS        = "strata:live_tok_s"
	MetricStrataLivePrefillTokS = "strata:live_prefill_tok_s_mean"
	MetricStrataEngineMaxCtx    = "strata:engine_max_context"
	MetricStrataLastHitRate     = "strata:last_hit_rate"

	// tensorfold gauges, counters and histograms.
	MetricTensorFoldRequestsRunning      = "tensorfold:requests_running"
	MetricTensorFoldNumRequestsRunning   = "tensorfold:num_requests_running"
	MetricTensorFoldRequestsWaiting      = "tensorfold:requests_waiting"
	MetricTensorFoldNumRequestsWaiting   = "tensorfold:num_requests_waiting"
	MetricTensorFoldGenTokensRunning     = "tensorfold:generation_tokens_running"
	MetricTensorFoldPromptTokens         = "tensorfold:prompt_tokens_total"
	MetricTensorFoldGenerationTokens     = "tensorfold:generation_tokens_total"
	MetricTensorFoldKVCacheUsageRatio    = "tensorfold:kv_cache_usage_ratio"
	MetricTensorFoldKVCacheUsagePerc     = "tensorfold:kv_cache_usage_perc"
	MetricTensorFoldMTPDrafted           = "tensorfold:mtp_drafted_total"
	MetricTensorFoldMTPAccepted          = "tensorfold:mtp_accepted_total"
	MetricTensorFoldSpecDraftTokens      = "tensorfold:spec_decode_num_draft_tokens_total"
	MetricTensorFoldSpecAcceptedTokens   = "tensorfold:spec_decode_num_accepted_tokens_total"
	MetricTensorFoldDecodeRounds         = "tensorfold:decode_rounds_total"
	MetricTensorFoldPreemptions          = "tensorfold:preemptions_total"
	MetricTensorFoldClientDisconnections = "tensorfold:client_disconnections_total"
	MetricTensorFoldDeviceMemoryBytes    = "tensorfold:device_memory_bytes"
	MetricTensorFoldDeviceMemoryPeak     = "tensorfold:device_memory_peak_bytes"
	MetricTensorFoldTTFT                 = "tensorfold:time_to_first_token_seconds"
	MetricTensorFoldTPOT                 = "tensorfold:request_time_per_output_token_seconds"
	MetricTensorFoldRequestLatency       = "tensorfold:request_latency_seconds"
	MetricTensorFoldE2ELatency           = "tensorfold:e2e_request_latency_seconds"
)

func enrichStrata(s *Stats, m map[string]float64) {
	s.LiveDecodeTokS = sumPtr(m, MetricStrataLiveTokS)
	s.LivePrefillTokS = sumPtr(m, MetricStrataLivePrefillTokS)
	s.KVCacheMaxTokens = sumPtr(m, MetricStrataEngineMaxCtx)
	s.ExpertCacheHitRate = sumPtr(m, MetricStrataLastHitRate)
	// Strata always emits zero draft counters; only mark speculation on once
	// draft or accepted tokens are non-zero.
	s.Speculation = s.SpecDraftTokens > 0 || s.SpecAcceptedTokens > 0
}

func enrichTensorFold(s *Stats, m map[string]float64) {
	if !hasAny(m, MetricRequestsRunning) {
		s.RequestsRunning = sumAny(m, MetricTensorFoldRequestsRunning, MetricTensorFoldNumRequestsRunning)
	}
	if !hasAny(m, MetricRequestsWaiting) {
		s.RequestsWaiting = sumAny(m, MetricTensorFoldRequestsWaiting, MetricTensorFoldNumRequestsWaiting)
	}
	if !hasAny(m, MetricKVCacheUsage, MetricKVCacheUsageOld) {
		if kv, ok := Max(m, MetricTensorFoldKVCacheUsageRatio); ok {
			s.KVCacheUsage = kv
		} else if kv, ok := Max(m, MetricTensorFoldKVCacheUsagePerc); ok {
			s.KVCacheUsage = kv
		}
	}
	if !hasAny(m, MetricPromptTokens) && hasAny(m, MetricTensorFoldPromptTokens) {
		s.PromptTokens = Sum(m, MetricTensorFoldPromptTokens)
	}
	if !hasAny(m, MetricGenerationTokens) && hasAny(m, MetricTensorFoldGenerationTokens, MetricTensorFoldGenTokensRunning) {
		// Adding generation_tokens_running keeps live decode tok/s moving while
		// a stream is still in flight.
		s.GenerationTokens = Sum(m, MetricTensorFoldGenerationTokens) + Sum(m, MetricTensorFoldGenTokensRunning)
	}
	if !hasAny(m, MetricSpecDraftTokens) && hasAny(m, MetricTensorFoldMTPDrafted, MetricTensorFoldSpecDraftTokens) {
		s.SpecDraftTokens = sumAny(m, MetricTensorFoldMTPDrafted, MetricTensorFoldSpecDraftTokens)
	}
	if !hasAny(m, MetricSpecAcceptedToken) && hasAny(m, MetricTensorFoldMTPAccepted, MetricTensorFoldSpecAcceptedTokens) {
		s.SpecAcceptedTokens = sumAny(m, MetricTensorFoldMTPAccepted, MetricTensorFoldSpecAcceptedTokens)
	}
	if s.SpecDraftTokens > 0 {
		s.SpecAcceptRate = s.SpecAcceptedTokens / s.SpecDraftTokens
	}
	s.Speculation = s.SpecDraftTokens > 0 || s.SpecAcceptedTokens > 0
	s.DecodeSteps = sumPtr(m, MetricTensorFoldDecodeRounds)
	if !hasAny(m, MetricNumPreemptions) && hasAny(m, MetricTensorFoldPreemptions) {
		s.Preemptions = Sum(m, MetricTensorFoldPreemptions)
	}
	s.DeviceMemoryBytes = sumPtr(m, MetricTensorFoldDeviceMemoryBytes)
	s.DeviceMemoryPeakBytes = sumPtr(m, MetricTensorFoldDeviceMemoryPeak)
	s.ClientDisconnects = sumPtr(m, MetricTensorFoldClientDisconnections)

	hs := Histograms(m,
		MetricTensorFoldTTFT,
		MetricTensorFoldTPOT,
		MetricTensorFoldRequestLatency,
		MetricTensorFoldE2ELatency,
	)
	if s.TTFT == nil {
		s.TTFT = latencyOf(hs, MetricTensorFoldTTFT)
	}
	if s.ITL == nil {
		s.ITL = latencyOf(hs, MetricTensorFoldTPOT)
	}
	if s.E2E == nil {
		if lat := latencyOf(hs, MetricTensorFoldRequestLatency); lat != nil {
			s.E2E = lat
		} else {
			s.E2E = latencyOf(hs, MetricTensorFoldE2ELatency)
		}
	}
}
