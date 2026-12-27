package recipe

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/host"
	"github.com/opengfx1030/bernie/internal/machine/topo"
)

// Modes.
const (
	ModeHost      = "host"
	ModeContainer = "container"
)

// DefaultPort is vLLM's port when the recipe sets none.
const DefaultPort = 8000

// DefaultShmSize is the container shared memory size when the recipe sets none.
const DefaultShmSize = "16g"

// ImageTunedMoE is the fork's tuned MoE config folder inside the vllm-rdna
// image. A host plan replaces it with PlanOptions.TunedMoE for the selected
// GPUs' architecture, or drops it: a container path never reaches a host
// process.
const ImageTunedMoE = "/src/vllm/tuned-moe"

const gib = 1 << 30

// Exec is the exact process a plan starts: argv, the environment added to
// (Env) and removed from (Unset) the inherited one, and the working
// directory. The runner fills it.
type Exec struct {
	Argv  []string `json:"argv"`
	Env   []string `json:"env,omitempty"`
	Unset []string `json:"unset,omitempty"`
	Dir   string   `json:"dir,omitempty"`
}

// Mount is one extra bind mount of a container plan.
type Mount struct {
	Host      string `json:"host"`
	Container string `json:"container"`
	ReadOnly  bool   `json:"read_only"`
}

// Plan is one resolved launch (spec terms: recipe + overrides + host).
type Plan struct {
	Recipe     string   `json:"recipe"`
	Name       string   `json:"name"`
	Mode       string   `json:"mode"`
	Entrypoint string   `json:"entrypoint"` // cli | api | command
	Engine     string   `json:"engine,omitempty"`
	Command    []string `json:"command,omitempty"`
	Model      string   `json:"model"`
	ServedName string   `json:"served_name,omitempty"`
	Host       string   `json:"host"` // --host; "" = vLLM default
	Port       int      `json:"port"`
	// Env is the vLLM environment. Unset lists variables to remove from the
	// inherited environment (env: KEY: null).
	Env   map[string]string `json:"env"`
	Unset []string          `json:"unset,omitempty"`
	// Args follow "serve": the model, then flags sorted by name.
	Args []string `json:"args"`
	// Settings holds the settings with a recipe-provided reason.
	Settings        []Setting `json:"settings,omitempty"`
	GPUs            []int     `json:"gpus"`
	HIPDevices      string    `json:"hip_devices"`
	GPUSelectReason string    `json:"gpu_select_reason"`
	// Restriction limits the GPUs bernie uses (spec §7.7).
	Restriction  string `json:"restriction,omitempty"`
	Image        string `json:"image,omitempty"`
	ImageDigest  string `json:"image_digest,omitempty"`
	EngineCommit string `json:"engine_commit,omitempty"`
	Variant      string `json:"variant,omitempty"`
	ShmSize      string `json:"shm_size,omitempty"`
	Pull         bool   `json:"pull"`
	// TunableOpProfile is the selected profile; TunableOpRows its host
	// directory (empty: no rows, or the per-user fallback).
	TunableOpProfile string   `json:"tunableop_profile,omitempty"`
	TunableOpRows    string   `json:"tunableop_rows,omitempty"`
	PathInputs       []string `json:"path_inputs"`
	Mounts           []Mount  `json:"mounts,omitempty"`
	// GroupAdd are the numeric group ids a container run needs to open the
	// GPU devices of the host (spec §8.2).
	GroupAdd []host.DeviceGroup `json:"group_add,omitempty"`
	// DeviceAccessRequest is the device access mode that was asked for:
	// classic, cdi or auto (spec §8.2).
	DeviceAccessRequest string `json:"device_access_request,omitempty"`
	// DeviceAccess is the mode the run uses: classic or cdi.
	DeviceAccess string `json:"device_access,omitempty"`
	// DeviceAccessReason says why that mode was chosen, in one sentence.
	DeviceAccessReason string `json:"device_access_reason,omitempty"`
	// CDIDevices are the CDI device names of the selected GPUs.
	CDIDevices []string `json:"cdi_devices,omitempty"`
	// ContainerHIPDevices are the HIP indices inside the container.
	ContainerHIPDevices string   `json:"container_hip_devices,omitempty"`
	Warnings            []string `json:"warnings"`
	// Adjustments are the changes the plan made so the recipe fits this
	// host (spec §7.10). An override is never adjusted. Absent when the
	// plan changed nothing.
	Adjustments []Adjustment `json:"adjustments,omitempty"`
	// Compose is the generated docker-compose.yml (container plans with an image).
	Compose string `json:"compose,omitempty"`
	Exec    *Exec  `json:"exec,omitempty"`
}

// PlanOptions are the inputs of BuildPlan. Sets are applied in order (config
// defaults first, then --set). GPUs nil means no GPU data (no selection).
// TunedMoE returns the host folder of the tuned MoE configs for one gfx
// architecture, or "" when there is none (host mode; nil means none).
type PlanOptions struct {
	Mode, Name, Variant string
	UseLatestTag        bool
	Sets                []string
	GPUs                []gpu.GPU
	Topo                *topo.Topology
	TunedMoE            func(gfx string) (string, error)
	// Restriction is the note of the GPU restriction of the environment
	// (spec §7.7). It is empty when nothing is restricted.
	Restriction string
}

// Modes returns the modes a recipe supports: host always, container when it
// names an image.
func Modes(r *Recipe) []string {
	if r.Container != nil && r.Container.Image != "" {
		return []string{ModeHost, ModeContainer}
	}
	return []string{ModeHost}
}

// BuildPlan turns a resolved recipe into a Plan.
func BuildPlan(r *Recipe, o PlanOptions) (*Plan, error) {
	if r.Fragment {
		return nil, fmt.Errorf("%s is a fragment; fragments are only used through extends", r.ID)
	}
	if o.Variant != "" {
		var err error
		if r, err = ApplyVariant(r, o.Variant); err != nil {
			return nil, err
		}
	}
	r, inputVals, err := Apply(r, o.Sets)
	if err != nil {
		return nil, err
	}
	if errs := Validate(r); len(errs) > 0 {
		return nil, fmt.Errorf("recipe %s is not valid:\n  %s", r.ID, strings.Join(errs, "\n  "))
	}
	mode, err := planMode(r, o.Mode)
	if err != nil {
		return nil, err
	}
	vals, err := inputValues(r, inputVals)
	if err != nil {
		return nil, err
	}
	interp := func(s string) string { return interpolate(s, vals) }
	adj, warn := fitContext(r, o.Sets, o.GPUs)

	p := &Plan{
		Recipe:      r.ID,
		Name:        o.Name,
		Variant:     o.Variant,
		Mode:        mode,
		Entrypoint:  r.Entrypoint,
		Engine:      r.Engine,
		Model:       interp(r.Model.Source),
		ServedName:  interp(r.Model.ServedName),
		Env:         map[string]string{},
		GPUs:        []int{},
		PathInputs:  []string{},
		Warnings:    []string{},
		Restriction: o.Restriction,
	}
	if len(r.Command) > 0 {
		p.Command = make([]string, len(r.Command))
		for i, c := range r.Command {
			p.Command[i] = interp(c)
		}
	}
	if adj != nil {
		p.Adjustments = append(p.Adjustments, *adj)
	}
	if warn != "" {
		p.Warnings = append(p.Warnings, warn)
	}
	if p.Name == "" {
		p.Name = r.ID
	}
	if !idPattern.MatchString(p.Name) || strings.HasPrefix(p.Name, "_") {
		return nil, fmt.Errorf("run name %q: use lowercase letters, digits, '.', '_' and '-'", p.Name)
	}
	if p.Entrypoint == "" {
		p.Entrypoint = "cli"
		if len(p.Command) > 0 {
			p.Entrypoint = "command"
		}
	}
	local := filepath.IsAbs(p.Model)
	planEnv(r, p, interp, local)
	if err := planArgs(r, p, interp); err != nil {
		return nil, err
	}
	planPaths(r, p, vals, local)
	if r.EnginePin != nil {
		p.EngineCommit = r.EnginePin.Commit
	}
	planContainer(r, p, o.UseLatestTag)
	if err := selectGPUs(r, p, o); err != nil {
		return nil, err
	}
	if w := topoWarning(r, p, o.Topo); w != "" {
		p.Warnings = append(p.Warnings, w)
	}
	if mode == ModeHost {
		if err := hostTunedMoE(p, o); err != nil {
			return nil, err
		}
	}
	planSettings(r, p, interp)
	return p, nil
}
