package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// HardwareSpec describes the v2 hardware block of a recipe.
type HardwareSpec struct {
	Arch             []string `json:"arch,omitempty"`
	GPUs             int      `json:"gpus,omitempty"`
	MinVRAMGiBPerGPU float64  `json:"min_vram_gib_per_gpu,omitempty"`
	MinRAMGiB        float64  `json:"min_ram_gib,omitempty"`
	ROCmMin          string   `json:"rocm_min,omitempty"`
	Topology         string   `json:"topology,omitempty"`
	TestedGPUs       []string `json:"tested_gpus,omitempty"`
}

// EnginePin pins the inference engine source and commit for a v2 recipe.
type EnginePin struct {
	Name   string `json:"name,omitempty"`
	Repo   string `json:"repo,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// RuntimeSpec describes docker and bare-metal runtime modes for a v2 recipe.
type RuntimeSpec struct {
	DefaultMode string         `json:"default_mode,omitempty"`
	Docker      *DockerRuntime `json:"docker,omitempty"`
	Bare        *BareRuntime   `json:"bare,omitempty"`
}

// DockerRuntime describes container execution settings in a v2 recipe.
type DockerRuntime struct {
	Image            string `json:"image,omitempty"`
	Digest           string `json:"digest,omitempty"`
	ShmSize          string `json:"shm_size,omitempty"`
	DeviceAccess     string `json:"device_access,omitempty"`
	TunableOpProfile string `json:"tunableop_profile,omitempty"`
	Pull             *bool  `json:"pull,omitempty"`
}

// BareRuntime describes host execution settings in a v2 recipe.
type BareRuntime struct {
	Command      []string `json:"command,omitempty"`
	Entrypoint   string   `json:"entrypoint,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	RequiresVenv *bool    `json:"requires_venv,omitempty"`
}

// VariantSpec defines a named overlay merged onto a recipe when selected.
type VariantSpec struct {
	Description string         `json:"description,omitempty"`
	Env         map[string]any `json:"env,omitempty"`
	Args        map[string]any `json:"args,omitempty"`
	Model       *Model         `json:"model,omitempty"`
	Hardware    *HardwareSpec  `json:"hardware,omitempty"`
	Requires    *Requires      `json:"requires,omitempty"`
}

func normalizeEngineName(name string) string {
	switch name {
	case "vllm-rdna":
		return "vllm"
	case "llama-cpp":
		return "llama.cpp"
	default:
		return name
	}
}

// normalizeV2 maps schema-2 blocks onto the normalized Spec fields used by
// validation, fitting, and planning.
func normalizeV2(r *Recipe) {
	if r == nil || r.Schema != 2 {
		return
	}
	if r.Requires.DownloadGB == 0 && r.Model.DownloadGB > 0 {
		r.Requires.DownloadGB = r.Model.DownloadGB
	}
	if r.Hardware != nil {
		if len(r.Requires.Arch) == 0 && len(r.Hardware.Arch) > 0 {
			r.Requires.Arch = append([]string(nil), r.Hardware.Arch...)
		}
		if r.Requires.GPUs == 0 && r.Hardware.GPUs > 0 {
			r.Requires.GPUs = r.Hardware.GPUs
		}
		if r.Requires.VRAMGiB == 0 && r.Hardware.MinVRAMGiBPerGPU > 0 {
			r.Requires.VRAMGiB = r.Hardware.MinVRAMGiBPerGPU
		}
		if r.Requires.RAMGiB == 0 && r.Hardware.MinRAMGiB > 0 {
			r.Requires.RAMGiB = r.Hardware.MinRAMGiB
		}
		if r.Requires.ROCmMin == "" && r.Hardware.ROCmMin != "" {
			r.Requires.ROCmMin = r.Hardware.ROCmMin
		}
		if r.Requires.Topology == "" && r.Hardware.Topology != "" {
			r.Requires.Topology = r.Hardware.Topology
		}
	}
	if r.Engine == "" && r.EnginePin != nil && r.EnginePin.Name != "" {
		r.Engine = r.EnginePin.Name
	}
	r.Engine = normalizeEngineName(r.Engine)
	if r.Runtime != nil {
		if dk := r.Runtime.Docker; dk != nil {
			if r.Container == nil {
				r.Container = &Container{}
			}
			if r.Container.Image == "" {
				r.Container.Image = dk.Image
			}
			if r.Container.Digest == "" {
				r.Container.Digest = dk.Digest
			}
			if r.Container.ShmSize == "" {
				r.Container.ShmSize = dk.ShmSize
			}
			if r.Container.DeviceAccess == "" {
				r.Container.DeviceAccess = dk.DeviceAccess
			}
			if r.Container.TunableOpProfile == "" {
				r.Container.TunableOpProfile = dk.TunableOpProfile
			}
			if r.Container.Pull == nil && dk.Pull != nil {
				v := *dk.Pull
				r.Container.Pull = &v
			}
		}
		if br := r.Runtime.Bare; br != nil {
			if len(r.Command) == 0 && len(br.Command) > 0 {
				r.Command = append([]string(nil), br.Command...)
			}
			if r.Entrypoint == "" && br.Entrypoint != "" {
				r.Entrypoint = br.Entrypoint
			}
		}
	}
	if len(r.Command) == 0 {
		for argKey, modelVal := range map[string]string{
			"model":             r.Model.Source,
			"served-model-name": r.Model.ServedName,
			"revision":          r.Model.Revision,
		} {
			if modelVal != "" {
				if v, ok := r.Args[argKey]; ok && scalarString(v) == modelVal {
					delete(r.Args, argKey)
				}
			}
		}
	}
}

// ContextTier returns the display tier for a context length.
func ContextTier(maxSeqLen int) string {
	switch {
	case maxSeqLen >= 262144:
		return "262K+"
	case maxSeqLen >= 204800:
		return "200K"
	case maxSeqLen >= 131072:
		return "128K"
	case maxSeqLen >= 65536:
		return "64K"
	default:
		return ""
	}
}

func recipeMaxSeqLen(r *Recipe) int {
	if r == nil {
		return 0
	}
	if r.Model.MaxSeqLen > 0 {
		return r.Model.MaxSeqLen
	}
	if n, ok := toInt(r.Args["max-model-len"]); ok && n > 0 {
		return n
	}
	return 0
}

// ApplyVariant merges the named variant overlay onto a copy of r. Null values
// delete keys (or unset env entries), matching extends merge semantics.
func ApplyVariant(r *Recipe, variant string) (*Recipe, error) {
	if variant == "" {
		return r, nil
	}
	v, ok := r.Variants[variant]
	if !ok {
		if len(r.Variants) == 0 {
			return nil, fmt.Errorf("recipe %s has no variant %q (no variants defined)", r.ID, variant)
		}
		return nil, fmt.Errorf("recipe %s has no variant %q (available: %s)", r.ID, variant, strings.Join(sortedKeys(r.Variants), ", "))
	}
	doc := docOf(r)
	patch, err := structToMap(v)
	if err != nil {
		return nil, fmt.Errorf("variant %s: %w", variant, err)
	}
	delete(patch, "description")
	if v.Hardware != nil {
		syncHardwareOverlay(doc, v.Hardware)
	}
	merge(doc, patch, "")
	out, err := decode(doc)
	if err != nil {
		return nil, fmt.Errorf("after variant %s: %w", variant, err)
	}
	out.ID, out.Source, out.Fragment, out.Extends, out.doc = r.ID, r.Source, r.Fragment, r.Extends, r.doc
	normalizeV2(out)
	return out, nil
}

func syncHardwareOverlay(doc map[string]any, hw *HardwareSpec) {
	req, ok := doc["requires"].(map[string]any)
	if !ok {
		req = map[string]any{}
		doc["requires"] = req
	}
	if len(hw.Arch) > 0 {
		req["arch"] = append([]string(nil), hw.Arch...)
	}
	if hw.GPUs > 0 {
		req["gpus"] = hw.GPUs
	}
	if hw.MinVRAMGiBPerGPU > 0 {
		req["vram_gib"] = hw.MinVRAMGiBPerGPU
	}
	if hw.MinRAMGiB > 0 {
		req["ram_gib"] = hw.MinRAMGiB
	}
	if hw.ROCmMin != "" {
		req["rocm_min"] = hw.ROCmMin
	}
	if hw.Topology != "" {
		req["topology"] = hw.Topology
	}
}

func structToMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// PinnedImage strips any mutable :tag (preserving registry host:port/path)
// and existing @digest, then appends @digest when digest is non-empty.
func PinnedImage(image, digest string) string {
	if image == "" || digest == "" {
		return image
	}
	base := image
	if i := strings.IndexByte(base, '@'); i >= 0 {
		base = base[:i]
	}
	lastSlash := strings.LastIndexByte(base, '/')
	lastColon := strings.LastIndexByte(base, ':')
	if lastColon > lastSlash {
		base = base[:lastColon]
	}
	if !strings.Contains(digest, ":") {
		digest = "sha256:" + digest
	}
	return base + "@" + digest
}
