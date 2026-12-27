package recipe

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/topo"
)

// planMode returns the mode of the plan (host by default) and checks that
// the recipe supports it.
func planMode(r *Recipe, mode string) (string, error) {
	if mode == "" {
		mode = ModeHost
	}
	switch mode {
	case ModeHost:
	case ModeContainer:
		if r.Container == nil {
			return "", fmt.Errorf("recipe %s needs features not in any published image; use --mode host", r.ID)
		}
	default:
		return "", fmt.Errorf("mode must be host or container, not %q", mode)
	}
	return mode, nil
}

// inputValues returns the value of every input: --set, then default.
// Required inputs must have one.
func inputValues(r *Recipe, given map[string]string) (map[string]string, error) {
	vals := map[string]string{}
	var missing []string
	for _, name := range sortedKeys(r.Inputs) {
		in := r.Inputs[name]
		v, ok := given[name]
		if !ok {
			v = in.Default
		}
		if in.Required && v == "" {
			hint := ""
			if in.Description != "" {
				hint = " (" + in.Description + ")"
			}
			missing = append(missing, fmt.Sprintf("input %s is required%s: --set %s=...", name, hint, name))
		}
		vals[name] = v
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("recipe %s: %s", r.ID, strings.Join(missing, "; "))
	}
	return vals, nil
}

// Env returns the environment of a recipe: the variables its launch sets.
// It is informational: the P2P checklist shows the communication variables
// of the recipe bernie would run.
func Env(set Set, id string) (topo.RecipeEnv, error) {
	r, err := set.Resolve(id)
	if err != nil {
		return topo.RecipeEnv{}, err
	}
	env := map[string]string{}
	for k, v := range r.Env {
		if v == nil {
			continue
		}
		env[k] = scalarString(v)
	}
	return topo.RecipeEnv{ID: r.ID, Env: env}, nil
}

// planEnv fills p.Env and p.Unset. HF_HUB_OFFLINE and TRANSFORMERS_OFFLINE
// default to 1 for a local model path and 0 for a Hugging Face repo id.
func planEnv(r *Recipe, p *Plan, interp func(string) string, local bool) {
	for _, k := range sortedKeys(r.Env) {
		v := r.Env[k]
		if v == nil {
			p.Unset = append(p.Unset, k)
			continue
		}
		p.Env[k] = interp(scalarString(v))
	}
	for _, k := range []string{"HF_HUB_OFFLINE", "TRANSFORMERS_OFFLINE"} {
		if _, set := r.Env[k]; !set {
			p.Env[k] = map[bool]string{true: "1", false: "0"}[local]
		}
	}
}

// planArgs renders the vllm flags into p.Args and sets p.Host and p.Port.
func planArgs(r *Recipe, p *Plan, interp func(string) string) error {
	args := map[string]any{}
	for k, v := range r.Args {
		args[k] = interpAny(v, interp)
	}
	if len(p.Command) == 0 {
		if p.ServedName != "" {
			args["served-model-name"] = p.ServedName
		}
		if revision := interp(r.Model.Revision); revision != "" {
			args["revision"] = revision
		}
	}
	flags, err := RenderArgs(args)
	if err != nil {
		return err
	}
	p.Args = flags
	if len(p.Command) == 0 {
		p.Args = append([]string{p.Model}, flags...)
	}
	p.Host = scalarString(args["host"])
	p.Port = DefaultPort
	if v, ok := args["port"]; ok && v != nil {
		n, ok := toInt(v)
		if !ok || n <= 0 || n > 65535 {
			return fmt.Errorf("args.port: want a TCP port, got %v", v)
		}
		p.Port = n
	}
	return nil
}

// planPaths fills p.PathInputs: path inputs and a local model are host paths
// (mounted in a container at the same path).
func planPaths(r *Recipe, p *Plan, vals map[string]string, local bool) {
	seen := map[string]bool{}
	addPath := func(path, what string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		if !filepath.IsAbs(path) {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s %q is not an absolute path", what, path))
			return
		}
		p.PathInputs = append(p.PathInputs, path)
		if _, err := os.Stat(path); err != nil {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s %s does not exist on this host", what, path))
		}
	}
	if local {
		addPath(p.Model, "model")
	}
	for _, name := range sortedKeys(r.Inputs) {
		if r.Inputs[name].Path {
			addPath(vals[name], "input "+name)
		}
	}
	sort.Strings(p.PathInputs)
}

// planContainer sets the image fields. Host mode selects the TunableOp
// profile from the loaded rocBLAS (runner), so it clears them.
func planContainer(r *Recipe, p *Plan, useLatest bool) {
	if r.Container != nil {
		p.Image = r.Container.Image
		if r.Container.Digest != "" {
			if useLatest {
				p.Warnings = append(p.Warnings, fmt.Sprintf("using mutable image tag %s; bypassing pinned digest %s (--latest)", r.Container.Image, r.Container.Digest))
			} else {
				p.Image = PinnedImage(r.Container.Image, r.Container.Digest)
				p.ImageDigest = r.Container.Digest
			}
		}
		p.ShmSize = r.Container.ShmSize
		if p.ShmSize == "" {
			p.ShmSize = DefaultShmSize
		}
		p.Pull = r.Container.Pull == nil || *r.Container.Pull
		p.TunableOpProfile = r.Container.TunableOpProfile
		p.DeviceAccessRequest = r.Container.DeviceAccess
	}
	if p.Mode == ModeHost {
		p.Image, p.ImageDigest, p.ShmSize, p.Pull, p.TunableOpProfile = "", "", "", false, ""
		p.DeviceAccessRequest = ""
	}
}

// hostTunedMoE replaces the image path of VLLM_TUNED_CONFIG_FOLDER with the
// host folder of the selected GPUs' architecture. When the selected GPUs
// have no single architecture with a folder, the variable is dropped (vLLM
// uses its built-in configs).
func hostTunedMoE(p *Plan, o PlanOptions) error {
	if p.Env["VLLM_TUNED_CONFIG_FOLDER"] != ImageTunedMoE {
		return nil
	}
	dir := ""
	if archs := gpu.Archs(o.GPUs, p.GPUs); len(archs) == 1 && o.TunedMoE != nil {
		d, err := o.TunedMoE(archs[0])
		if err != nil {
			return fmt.Errorf("tuned MoE configs for %s: %w", archs[0], err)
		}
		dir = d
	}
	if dir == "" {
		delete(p.Env, "VLLM_TUNED_CONFIG_FOLDER")
		return nil
	}
	p.Env["VLLM_TUNED_CONFIG_FOLDER"] = dir
	return nil
}
