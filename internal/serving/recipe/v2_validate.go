package recipe

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/opengfx1030/bernie/internal/machine/topo"
)

var (
	sha256DigestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	longTierRe     = regexp.MustCompile(`(?i)^(200|256|262)K`)
)

func validateV2Receipts(r *Recipe) []string {
	if r == nil || r.Schema != 2 {
		return nil
	}
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }

	maxSeq := recipeMaxSeqLen(r)
	if r.Status == "experimental" && maxSeq > 0 && maxSeq < 65536 {
		add("model.max_seq_len: must be >= 65536 for status experimental, got %d", maxSeq)
	}
	if r.Status == "validated" && maxSeq < 204800 {
		add("model.max_seq_len: validated recipe requires max_seq_len >= 204800, got %d", maxSeq)
	}

	for i, rc := range r.Receipts {
		if rc.Stage != "B" && rc.Stage != "partial" {
			add("receipts[%d].stage: want \"B\" or \"partial\", got %q", i, rc.Stage)
		}
		if rc.ImageDigest != "" && !sha256DigestRe.MatchString(rc.ImageDigest) {
			add("receipts[%d].image_digest: must match sha256:<64 hex>, got %q", i, rc.ImageDigest)
		}
		if rc.effectivePowerCapW() <= 0 {
			add("receipts[%d].envelope.power_cap_w: must be > 0", i)
		}
		if rc.Gates != nil {
			if rc.Gates.KFDEvictedMSDelta != nil && *rc.Gates.KFDEvictedMSDelta != 0 {
				add("receipts[%d].gates.kfd_evicted_ms_delta: want 0, got %d", i, *rc.Gates.KFDEvictedMSDelta)
			}
			if rc.Gates.ZeroNaNs != nil && !*rc.Gates.ZeroNaNs {
				add("receipts[%d].gates.zero_nans: must be true", i)
			}
		}
		for j, cp := range rc.ColdPrefill {
			switch cp.Needle {
			case "", "pass", "fail", "skip":
			default:
				add("receipts[%d].cold_prefill[%d].needle: want pass, fail or skip, got %q", i, j, cp.Needle)
			}
		}
	}
	if r.Status != "validated" {
		return errs
	}
	if len(r.Receipts) == 0 {
		add("receipts: validated schema 2 recipe requires at least one stage \"B\" receipt")
		return errs
	}
	var lastStageB *Receipt
	for i := range r.Receipts {
		rc := &r.Receipts[i]
		if rc.Stage == "B" {
			lastStageB = rc
			if len(stageBReceiptErrors(r, *rc)) == 0 {
				return errs
			}
		}
	}
	if lastStageB == nil {
		add("receipts: validated schema 2 recipe requires at least one stage \"B\" receipt")
		return errs
	}
	for _, msg := range stageBReceiptErrors(r, *lastStageB) {
		add("receipts (stage B): %s", msg)
	}
	return errs
}

// ValidateReceiptForStageB checks rc against the Stage B promotion gates.
// When maxSeqLen > 0, it supplies the fallback max context length if the
// receipt envelope omits it and also ensures maxSeqLen >= 204800.
func ValidateReceiptForStageB(rc Receipt, maxSeqLen int) []string {
	var r *Recipe
	if maxSeqLen > 0 {
		r = &Recipe{Spec: Spec{Model: Model{MaxSeqLen: maxSeqLen}}}
	}
	errs := stageBReceiptErrors(r, rc)
	if maxSeqLen > 0 && maxSeqLen < 204800 && rc.Envelope != nil && rc.Envelope.MaxSeqLen >= 204800 {
		errs = append(errs, fmt.Sprintf("max_seq_len must be >= 204800, got %d", maxSeqLen))
	}
	return errs
}

func stageBReceiptErrors(r *Recipe, rc Receipt) []string {
	var errs []string
	maxSeq := 0
	if rc.Envelope != nil {
		maxSeq = rc.Envelope.MaxSeqLen
	}
	if maxSeq == 0 && r != nil {
		maxSeq = recipeMaxSeqLen(r)
	}
	if maxSeq < 204800 {
		errs = append(errs, "envelope.max_seq_len must be >= 204800")
	}
	if rc.effectivePowerCapW() <= 0 {
		errs = append(errs, "envelope.power_cap_w must be > 0")
	}
	if strings.TrimSpace(rc.EngineCommit) == "" {
		errs = append(errs, "engine_commit is required")
	}
	if rc.Mode == "docker" && !sha256DigestRe.MatchString(rc.ImageDigest) {
		errs = append(errs, "image_digest matching sha256:<64 hex> is required for docker mode")
	}
	if rc.Envelope == nil || rc.Envelope.MaxSeqs < 4 {
		errs = append(errs, "envelope.max_seqs must be >= 4")
	}
	if rc.Gates == nil || rc.Gates.KFDEvictedMSDelta == nil || *rc.Gates.KFDEvictedMSDelta != 0 {
		errs = append(errs, "gates.kfd_evicted_ms_delta must be 0")
	}
	if rc.Gates == nil || rc.Gates.ZeroNaNs == nil || !*rc.Gates.ZeroNaNs {
		errs = append(errs, "gates.zero_nans must be true")
	}
	if rc.Gates == nil || rc.Gates.NeedleAllPass == nil || !*rc.Gates.NeedleAllPass {
		errs = append(errs, "gates.needle_all_pass must be true")
	}
	if rc.Gates == nil || rc.Gates.CachedTokensCold == nil || *rc.Gates.CachedTokensCold != 0 {
		errs = append(errs, "gates.cached_tokens_cold must be 0")
	}
	hasLongPrefill := false
	for _, cp := range rc.ColdPrefill {
		if cp.Needle != "pass" {
			continue
		}
		if cp.promptLen() >= 180000 || (cp.promptLen() == 0 && longTierRe.MatchString(cp.Tier)) {
			hasLongPrefill = true
			break
		}
	}
	if !hasLongPrefill {
		errs = append(errs, "cold_prefill requires a needle=pass point with prompt_tok >= 180000 or tier 200K/256K/262K")
	}
	if rc.DecodeC1 == nil || rc.DecodeC1.Math512.rate() <= 0 || rc.DecodeC1.Code512.rate() <= 0 {
		errs = append(errs, "decode_c1 requires math512 and code512 decode rates > 0")
	}
	hasConc4 := false
	for _, cc := range rc.Concurrent {
		if cc.level() >= 4 {
			hasConc4 = true
			break
		}
	}
	if !hasConc4 {
		errs = append(errs, "concurrent requires a point with c >= 4")
	}
	if rc.Mixed == nil || rc.Mixed.Stalls250ms == nil {
		errs = append(errs, "mixed.stalls_250ms is required")
	}
	return errs
}

func topoWarning(r *Recipe, p *Plan, tp *topo.Topology) string {
	req := r.Requires.Topology
	if (req != "same_switch" && req != "p2p_required") || tp == nil || len(p.GPUs) < 2 {
		return ""
	}
	switches := map[string]bool{}
	for _, idx := range p.GPUs {
		for _, nd := range tp.Nodes {
			if nd.HIPIndex == idx {
				switches[nd.Switch] = true
			}
		}
	}
	if len(switches) > 1 || switches[""] {
		return fmt.Sprintf("recipe %s requires topology %s, but selected GPUs %s span multiple PCIe switches", r.ID, req, p.HIPDevices)
	}
	if req == "p2p_required" {
		for i := 0; i < len(p.GPUs); i++ {
			for j := i + 1; j < len(p.GPUs); j++ {
				if pair, ok := tp.PairOf(p.GPUs[i], p.GPUs[j]); !ok || !pair.P2P {
					return fmt.Sprintf("recipe %s requires topology p2p_required, but GPUs %d and %d lack an enabled P2P link", r.ID, p.GPUs[i], p.GPUs[j])
				}
			}
		}
	}
	return ""
}
