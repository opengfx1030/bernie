// Package qualify runs the Stage B qualification suite against an
// OpenAI-compatible vLLM endpoint and stores verified receipt results.
package qualify

import (
	"fmt"
	"os"
	"time"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/host"
	"github.com/opengfx1030/bernie/internal/machine/rocm"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

// Default envelope parameters for full Stage B qualification runs.
const (
	DefaultMaxSeqLen = 262144
	DefaultMaxSeqs   = 4
)

var defaultTiers = []TierSpec{
	{Name: "64K", PromptTokens: 65536},
	{Name: "128K", PromptTokens: 131072},
	{Name: "200K", PromptTokens: 204800},
	{Name: "262K", PromptTokens: 262144},
}

// TierSpec defines one cold-prefill context tier and target prompt length.
type TierSpec struct {
	Name         string `json:"name"`
	PromptTokens int    `json:"prompt_tokens"`
}

// Options configures a qualification run.
type Options struct {
	URL          string     `json:"url"`
	Model        string     `json:"model"`
	RecipeID     string     `json:"recipe_id,omitempty"`
	RunName      string     `json:"run_name,omitempty"`
	Mode         string     `json:"mode,omitempty"`
	EngineCommit string     `json:"engine_commit,omitempty"`
	ImageDigest  string     `json:"image_digest,omitempty"`
	KVDtype      string     `json:"kv_dtype,omitempty"`
	Speculator   string     `json:"speculator,omitempty"`
	MaxSeqLen    int        `json:"max_seq_len,omitempty"`
	MaxSeqs      int        `json:"max_seqs,omitempty"`
	Tiers        []TierSpec `json:"tiers,omitempty"`
	Quick        bool       `json:"quick,omitempty"`
	AllowRemote  bool       `json:"allow_remote,omitempty"`
	Seed         int64      `json:"seed,omitempty"`
	Tag          string     `json:"tag,omitempty"`
	ServerPID    int        `json:"server_pid,omitempty"`
}

// Result is one saved qualification run and its generated recipe receipt.
type Result struct {
	ID           string            `json:"id"`
	Time         time.Time         `json:"time"`
	URL          string            `json:"url"`
	Model        string            `json:"model"`
	RecipeID     string            `json:"recipe_id,omitempty"`
	RunName      string            `json:"run_name,omitempty"`
	Stage        string            `json:"stage"`
	Pass         bool              `json:"pass"`
	GateFailures []string          `json:"gate_failures,omitempty"`
	Receipt      recipe.Receipt    `json:"receipt"`
	Regression   *RegressionReport `json:"regression,omitempty"`
}

// RegressionItem compares one metric against a target recipe receipt baseline.
type RegressionItem struct {
	Metric   string  `json:"metric"`
	Expected float64 `json:"expected"`
	Actual   float64 `json:"actual"`
	DeltaPct float64 `json:"delta_pct"`
	Status   string  `json:"status"`
}

// RegressionReport summarizes comparisons against a target recipe.
type RegressionReport struct {
	RecipeID string           `json:"recipe_id,omitempty"`
	Status   string           `json:"status"`
	Items    []RegressionItem `json:"items,omitempty"`
}

func resolveTiers(o Options) []TierSpec {
	if len(o.Tiers) > 0 {
		out := make([]TierSpec, 0, len(o.Tiers))
		for _, t := range o.Tiers {
			pt := t.PromptTokens
			if o.MaxSeqLen > 0 && pt > o.MaxSeqLen {
				pt = o.MaxSeqLen
			}
			if pt > 0 {
				out = append(out, TierSpec{Name: t.Name, PromptTokens: pt})
			}
		}
		return out
	}
	if o.Quick {
		return []TierSpec{{Name: "16K", PromptTokens: min(16384, o.MaxSeqLen)}}
	}
	var out []TierSpec
	for _, t := range defaultTiers {
		if t.PromptTokens <= o.MaxSeqLen {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []TierSpec{{Name: fmt.Sprintf("%d", o.MaxSeqLen), PromptTokens: o.MaxSeqLen}}
	}
	return out
}

func buildEnvelope(o Options, gpus []gpu.GPU, tel []gpu.Sample, h host.Info, r rocm.Report) *recipe.ReceiptEnvelope {
	env := &recipe.ReceiptEnvelope{
		Host:       h.Hostname,
		KVDtype:    o.KVDtype,
		Speculator: o.Speculator,
		MaxSeqs:    o.MaxSeqs,
		MaxSeqLen:  o.MaxSeqLen,
		GPUs:       len(gpus),
		ROCm:       r.HIPVersion,
	}
	if env.Host == "" {
		env.Host, _ = os.Hostname()
	}
	if env.ROCm == "" && len(r.Installs) > 0 {
		env.ROCm = r.Installs[0].Version
	}
	if len(gpus) > 0 {
		env.GPU, env.Arch = gpus[0].Name, gpus[0].GFX
		var capSum float64
		var capN int
		for _, g := range gpus {
			if g.PowerCapW > 0 {
				capSum += g.PowerCapW
				capN++
			}
		}
		if capN > 0 {
			env.PowerCapW = capSum / float64(capN)
		}
	}
	if len(tel) > 0 {
		powers := make([]float64, len(tel))
		var maxVRAM uint64
		for i, s := range tel {
			powers[i] = s.PowerW
			if s.VRAMUsed > maxVRAM {
				maxVRAM = s.VRAMUsed
			}
		}
		env.ActualPowerWPerGPU = powers
		if maxVRAM > 0 {
			env.ResidentVRAMGiBPerGPU = float64(maxVRAM) / (1 << 30)
		}
	}
	return env
}

func partialGateFailures(rc recipe.Receipt) []string {
	var errs []string
	if rc.Gates == nil {
		return []string{"gates missing"}
	}
	if rc.Gates.NeedleAllPass == nil || !*rc.Gates.NeedleAllPass {
		errs = append(errs, "gates.needle_all_pass must be true")
	}
	if rc.Gates.ZeroNaNs == nil || !*rc.Gates.ZeroNaNs {
		errs = append(errs, "gates.zero_nans must be true")
	}
	if rc.Gates.KFDEvictedMSDelta != nil && *rc.Gates.KFDEvictedMSDelta != 0 {
		errs = append(errs, fmt.Sprintf("gates.kfd_evicted_ms_delta must be 0, got %d", *rc.Gates.KFDEvictedMSDelta))
	}
	return errs
}
