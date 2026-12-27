package recipe

// Receipt records one verified benchmark and stability measurement.
type Receipt struct {
	Date          string             `json:"date,omitempty"`
	Stage         string             `json:"stage,omitempty"`
	HostGPU       string             `json:"host_gpu,omitempty"`
	GPUs          int                `json:"gpus,omitempty"`
	Mode          string             `json:"mode,omitempty"`
	Engine        string             `json:"engine,omitempty"`
	EngineCommit  string             `json:"engine_commit,omitempty"`
	ImageDigest   string             `json:"image_digest,omitempty"`
	ROCm          string             `json:"rocm,omitempty"`
	PowerCapW     float64            `json:"power_cap_w,omitempty"`
	VRAMPerGPUGiB float64            `json:"vram_per_gpu_gib,omitempty"`
	Envelope      *ReceiptEnvelope   `json:"envelope,omitempty"`
	Gates         *ReceiptGates      `json:"gates,omitempty"`
	ColdPrefill   []ColdPrefillPoint `json:"cold_prefill,omitempty"`
	DecodeC1      *DecodeC1Spec      `json:"decode_c1,omitempty"`
	SpecDecode    *SpecDecodeStats   `json:"spec_decode,omitempty"`
	Concurrent    []ConcurrentPoint  `json:"concurrent,omitempty"`
	Mixed         *MixedGuard        `json:"mixed,omitempty"`
	WarmPrefix    any                `json:"warm_prefix,omitempty"`
	Quality       any                `json:"quality,omitempty"`
	Notes         string             `json:"notes,omitempty"`
}

// ReceiptEnvelope records the serving envelope tested by a receipt.
type ReceiptEnvelope struct {
	Host                  string  `json:"host,omitempty"`
	GPU                   string  `json:"gpu,omitempty"`
	Arch                  string  `json:"arch,omitempty"`
	GPUs                  int     `json:"gpus,omitempty"`
	Topology              string  `json:"topology,omitempty"`
	PowerCapW             float64 `json:"power_cap_w,omitempty"`
	ActualPowerWPerGPU    any     `json:"actual_power_w_per_gpu,omitempty"`
	ROCm                  string  `json:"rocm,omitempty"`
	Kernel                string  `json:"kernel,omitempty"`
	KVDtype               string  `json:"kv_dtype,omitempty"`
	Speculator            string  `json:"speculator,omitempty"`
	MaxSeqs               int     `json:"max_seqs,omitempty"`
	MaxSeqLen             int     `json:"max_seq_len,omitempty"`
	MaxNumSeqs            int     `json:"max_num_seqs,omitempty"`
	TotalKVCapacity       int     `json:"total_kv_capacity,omitempty"`
	ResidentVRAMGiBPerGPU float64 `json:"resident_vram_gib_per_gpu,omitempty"`
	OffloadVRAMMiB        float64 `json:"offload_vram_mib,omitempty"`
	TP                    int     `json:"tp,omitempty"`
	PP                    int     `json:"pp,omitempty"`
	DP                    int     `json:"dp,omitempty"`
}

// ReceiptGates records hard correctness and stability gate outcomes.
type ReceiptGates struct {
	LoopbackOnly      *bool `json:"loopback_only,omitempty"`
	CleanFlags        *bool `json:"clean_flags,omitempty"`
	KFDEvictedMSDelta *int  `json:"kfd_evicted_ms_delta,omitempty"`
	CachedTokensCold  *int  `json:"cached_tokens_cold,omitempty"`
	ZeroROCmMaps      *bool `json:"zero_rocm_maps,omitempty"`
	ZeroNaNs          *bool `json:"zero_nans,omitempty"`
	NeedleAllPass     *bool `json:"needle_all_pass,omitempty"`
	ABBARepeats       int   `json:"abba_repeats,omitempty"`
}

// ColdPrefillPoint records one cold-prefill throughput sample.
type ColdPrefillPoint struct {
	Tier         string  `json:"tier,omitempty"`
	PromptTokens int     `json:"prompt_tokens,omitempty"`
	PromptTok    int     `json:"prompt_tok,omitempty"`
	CachedTokens int     `json:"cached_tokens,omitempty"`
	TokS         float64 `json:"tok_s,omitempty"`
	EffPFTokS    float64 `json:"eff_pf_tok_s,omitempty"`
	DecTokS      float64 `json:"dec_tok_s,omitempty"`
	TTFTS        float64 `json:"ttft_s,omitempty"`
	TTFTMS       float64 `json:"ttft_ms,omitempty"`
	Needle       string  `json:"needle,omitempty"`
}

func (p ColdPrefillPoint) promptLen() int {
	if p.PromptTok > 0 {
		return p.PromptTok
	}
	return p.PromptTokens
}

func (p ColdPrefillPoint) rate() float64 {
	if p.EffPFTokS > 0 {
		return p.EffPFTokS
	}
	return p.TokS
}

// DecodeC1Spec holds single-stream decode cells for math and code prompts.
type DecodeC1Spec struct {
	Math512 *DecodeCell      `json:"math512,omitempty"`
	Code512 *DecodeCell      `json:"code512,omitempty"`
	Spec    *SpecDecodeStats `json:"spec,omitempty"`
}

// DecodeCell summarizes one single-stream decode benchmark cell.
type DecodeCell struct {
	TokS     float64 `json:"tok_s,omitempty"`
	DecTokS  float64 `json:"dec_tok_s,omitempty"`
	TTFTMS   float64 `json:"ttft_ms,omitempty"`
	ITLP50MS float64 `json:"itl_p50_ms,omitempty"`
	ITLP95MS float64 `json:"itl_p95_ms,omitempty"`
	ITLP99MS float64 `json:"itl_p99_ms,omitempty"`
	MeanTokS float64 `json:"mean_tok_s,omitempty"`
	MinTokS  float64 `json:"min_tok_s,omitempty"`
	MaxTokS  float64 `json:"max_tok_s,omitempty"`
	Samples  int     `json:"samples,omitempty"`
}

func (c *DecodeCell) rate() float64 {
	if c == nil {
		return 0
	}
	if c.DecTokS > 0 {
		return c.DecTokS
	}
	return c.TokS
}

// SpecDecodeStats summarizes speculative decoding acceptance metrics.
type SpecDecodeStats struct {
	Method         string  `json:"method,omitempty"`
	DraftTokens    int     `json:"draft_tokens,omitempty"`
	AcceptRate     float64 `json:"accept_rate,omitempty"`
	TokPerStep     float64 `json:"tok_per_step,omitempty"`
	SpecOffDecTokS float64 `json:"spec_off_dec_tok_s,omitempty"`
	TokensPerChunk float64 `json:"tokens_per_chunk,omitempty"`
}

// ConcurrentPoint records aggregate throughput at one concurrency level.
type ConcurrentPoint struct {
	Concurrency int     `json:"concurrency,omitempty"`
	C           int     `json:"c,omitempty"`
	AggTokS     float64 `json:"agg_tok_s,omitempty"`
	PerReqTokS  float64 `json:"per_req_tok_s,omitempty"`
	TTFTP50MS   float64 `json:"ttft_p50_ms,omitempty"`
	ITLP50MS    float64 `json:"itl_p50_ms,omitempty"`
	ITLP95MS    float64 `json:"itl_p95_ms,omitempty"`
	ITLMaxMS    float64 `json:"itl_max_ms,omitempty"`
	PromptToks  int     `json:"prompt_tokens,omitempty"`
	PromptCtx   int     `json:"prompt_ctx,omitempty"`
	OutputToks  int     `json:"output_tokens,omitempty"`
}

func (p ConcurrentPoint) level() int {
	if p.C > 0 {
		return p.C
	}
	return p.Concurrency
}

// MixedGuard records mixed prefill+decode stall measurements.
type MixedGuard struct {
	Workload         string  `json:"workload,omitempty"`
	BGPFTokS         float64 `json:"bg_pf_tok_s,omitempty"`
	DecTokS          float64 `json:"dec_tok_s,omitempty"`
	DuringPFITLP50MS float64 `json:"during_pf_itl_p50_ms,omitempty"`
	DuringPFITLP95MS float64 `json:"during_pf_itl_p95_ms,omitempty"`
	Stalls250ms      *int    `json:"stalls_250ms,omitempty"`
	Stalls500MS      *int    `json:"stalls_500ms,omitempty"`
	MaxGapMS         float64 `json:"max_gap_ms,omitempty"`
	AggTokS          float64 `json:"agg_tok_s,omitempty"`
	Pass             *bool   `json:"pass,omitempty"`
}

// PerfHeadline is the concise receipt summary shown in recipe listings.
type PerfHeadline struct {
	DecodeC1TokS  float64 `json:"decode_c1_tok_s,omitempty"`
	PeakAggTokS   float64 `json:"peak_agg_tok_s,omitempty"`
	PrefillTokS   float64 `json:"prefill_tok_s,omitempty"`
	PowerCapW     float64 `json:"power_cap_w,omitempty"`
	VRAMPerGPUGiB float64 `json:"vram_per_gpu_gib,omitempty"`
	Mode          string  `json:"mode,omitempty"`
	Stage         string  `json:"stage,omitempty"`
	HostGPU       string  `json:"host_gpu,omitempty"`
	ReceiptCount  int     `json:"receipt_count,omitempty"`
}

func (rc Receipt) effectivePowerCapW() float64 {
	if rc.Envelope != nil && rc.Envelope.PowerCapW > 0 {
		return rc.Envelope.PowerCapW
	}
	return rc.PowerCapW
}

func (rc Receipt) effectiveHostGPU() string {
	if rc.Envelope != nil && rc.Envelope.GPU != "" {
		return rc.Envelope.GPU
	}
	return rc.HostGPU
}

func (rc Receipt) effectiveVRAMPerGPUGiB() float64 {
	if rc.Envelope != nil && rc.Envelope.ResidentVRAMGiBPerGPU > 0 {
		return rc.Envelope.ResidentVRAMGiBPerGPU
	}
	return rc.VRAMPerGPUGiB
}

// ExtractPerfHeadline builds a concise headline from the first stage "B"
// receipt, falling back to the first receipt overall (matching v2-lib.mjs).
func ExtractPerfHeadline(receipts []Receipt) *PerfHeadline {
	if len(receipts) == 0 {
		return nil
	}
	rc := receipts[0]
	for i := range receipts {
		if receipts[i].Stage == "B" {
			rc = receipts[i]
			break
		}
	}
	h := &PerfHeadline{
		PowerCapW:     rc.effectivePowerCapW(),
		VRAMPerGPUGiB: rc.effectiveVRAMPerGPUGiB(),
		Mode:          rc.Mode,
		Stage:         rc.Stage,
		HostGPU:       rc.effectiveHostGPU(),
		ReceiptCount:  len(receipts),
	}
	if rc.DecodeC1 != nil {
		if v := rc.DecodeC1.Math512.rate(); v > 0 {
			h.DecodeC1TokS = v
		} else if v := rc.DecodeC1.Code512.rate(); v > 0 {
			h.DecodeC1TokS = v
		}
	}
	if len(rc.ColdPrefill) > 0 {
		h.PrefillTokS = rc.ColdPrefill[0].rate()
	}
	for _, cc := range rc.Concurrent {
		if cc.AggTokS > h.PeakAggTokS {
			h.PeakAggTokS = cc.AggTokS
		}
	}
	return h
}
