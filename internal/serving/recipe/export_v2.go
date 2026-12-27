package recipe

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var urlBasicAuthRe = regexp.MustCompile(`://[^/\s]+:[^/\s]+@`)

// ExportV2YAML renders a resolved recipe as clean schema-2 YAML matching
// schema/recipe.v2.schema.json (omitting v1-only top-level keys).
func ExportV2YAML(r *Recipe) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("recipe is nil")
	}
	doc := map[string]any{
		"schema": 2,
	}
	if r.ID != "" {
		doc["id"] = r.ID
	}
	if r.Name != "" {
		doc["name"] = r.Name
	}
	if r.Description != "" {
		doc["description"] = r.Description
	}
	if r.Status != "" {
		doc["status"] = r.Status
	}
	if r.Model != (Model{}) {
		if m, err := structToMap(r.Model); err == nil && len(m) > 0 {
			doc["model"] = m
		}
	}
	if hw := exportHardware(r); hw != nil {
		if m, err := structToMap(hw); err == nil && len(m) > 0 {
			doc["hardware"] = m
		}
	}
	if eng := exportEnginePin(r); eng != nil {
		if m, err := structToMap(eng); err == nil && len(m) > 0 {
			doc["engine"] = m
		}
	}
	if rt := exportRuntime(r); rt != nil {
		if m, err := structToMap(rt); err == nil && len(m) > 0 {
			doc["runtime"] = m
		}
	}
	if len(r.Inputs) > 0 {
		if m, err := structToMap(r.Inputs); err == nil && len(m) > 0 {
			doc["inputs"] = m
		}
	}
	if len(r.Env) > 0 {
		doc["env"] = r.Env
	}
	if len(r.Args) > 0 {
		doc["args"] = r.Args
	}
	if len(r.Why) > 0 {
		doc["why"] = r.Why
	}
	if len(r.Variants) > 0 {
		if m, err := structToMap(r.Variants); err == nil && len(m) > 0 {
			doc["variants"] = m
		}
	}
	if len(r.Receipts) > 0 {
		if m, err := structToMap(map[string]any{"receipts": r.Receipts}); err == nil && m["receipts"] != nil {
			doc["receipts"] = m["receipts"]
		}
	}
	return yaml.Marshal(yamlSafe(doc))
}

func exportHardware(r *Recipe) *HardwareSpec {
	if r.Hardware != nil {
		hw := *r.Hardware
		if len(hw.Arch) == 0 && len(r.Requires.Arch) > 0 {
			hw.Arch = append([]string(nil), r.Requires.Arch...)
		}
		if hw.GPUs == 0 {
			hw.GPUs = r.Requires.GPUs
		}
		if hw.MinVRAMGiBPerGPU == 0 {
			hw.MinVRAMGiBPerGPU = r.Requires.VRAMGiB
		}
		if hw.MinRAMGiB == 0 {
			hw.MinRAMGiB = r.Requires.RAMGiB
		}
		if hw.ROCmMin == "" {
			hw.ROCmMin = r.Requires.ROCmMin
		}
		if hw.Topology == "" {
			hw.Topology = r.Requires.Topology
		}
		return &hw
	}
	rq := r.Requires
	if len(rq.Arch) == 0 && rq.GPUs == 0 && rq.VRAMGiB == 0 && rq.RAMGiB == 0 && rq.ROCmMin == "" && rq.Topology == "" {
		return nil
	}
	return &HardwareSpec{
		Arch:             append([]string(nil), rq.Arch...),
		GPUs:             rq.GPUs,
		MinVRAMGiBPerGPU: rq.VRAMGiB,
		MinRAMGiB:        rq.RAMGiB,
		ROCmMin:          rq.ROCmMin,
		Topology:         rq.Topology,
	}
}

func exportEnginePin(r *Recipe) *EnginePin {
	if r.EnginePin != nil {
		ep := *r.EnginePin
		if ep.Name == "" {
			ep.Name = v2EngineName(r.Engine)
		}
		return &ep
	}
	if r.Engine == "" {
		return nil
	}
	return &EnginePin{Name: v2EngineName(r.Engine)}
}

func v2EngineName(name string) string {
	if name == "vllm" {
		return "vllm-rdna"
	}
	return name
}

func exportRuntime(r *Recipe) *RuntimeSpec {
	if r.Runtime != nil {
		rt := *r.Runtime
		if rt.Docker == nil && r.Container != nil {
			rt.Docker = dockerFromContainer(r.Container)
		}
		if rt.Bare == nil && (len(r.Command) > 0 || r.Entrypoint != "") {
			rt.Bare = &BareRuntime{
				Command:    append([]string(nil), r.Command...),
				Entrypoint: r.Entrypoint,
			}
		}
		return &rt
	}
	var rt RuntimeSpec
	if r.Container != nil {
		rt.Docker = dockerFromContainer(r.Container)
		rt.DefaultMode = "docker"
	}
	if len(r.Command) > 0 || r.Entrypoint != "" {
		rt.Bare = &BareRuntime{
			Command:    append([]string(nil), r.Command...),
			Entrypoint: r.Entrypoint,
		}
		if rt.DefaultMode == "" {
			rt.DefaultMode = "bare"
		}
	}
	if rt.Docker == nil && rt.Bare == nil {
		return nil
	}
	return &rt
}

func dockerFromContainer(c *Container) *DockerRuntime {
	if c == nil {
		return nil
	}
	dk := &DockerRuntime{
		Image:            c.Image,
		Digest:           c.Digest,
		ShmSize:          c.ShmSize,
		DeviceAccess:     c.DeviceAccess,
		TunableOpProfile: c.TunableOpProfile,
	}
	if c.Pull != nil {
		v := *c.Pull
		dk.Pull = &v
	}
	return dk
}

// ScrubEnv returns a copy of env with sensitive keys and secret-bearing values omitted.
func ScrubEnv(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if IsSensitiveEnvKey(k) || isSensitiveValue(v) {
			continue
		}
		out[k] = v
	}
	return out
}

// IsSensitiveEnvKey reports whether an environment variable name holds secrets.
func IsSensitiveEnvKey(k string) bool {
	u := strings.ToUpper(k)
	switch u {
	case "HF_TOKEN", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "COOKIE",
		"APIKEY", "API_KEY", "AUTHORIZATION", "BEARER",
		"CREDENTIAL", "CREDENTIALS", "HFTOKEN", "AUTHTOKEN", "DATABASE_URL":
		return true
	}
	for _, needle := range []string{
		"_TOKEN", "_KEY", "_SECRET", "_PASSWORD", "PASSWD", "_PASS",
		"_AUTH", "BEARER", "COOKIE", "CREDENTIAL", "APIKEY",
		"HFTOKEN", "AUTHTOKEN", "_DSN",
	} {
		if strings.Contains(u, needle) {
			return true
		}
	}
	return false
}

func isSensitiveValue(v string) bool {
	if v == "" {
		return false
	}
	vl := strings.ToLower(v)
	return strings.Contains(vl, "bearer ") ||
		strings.Contains(v, "sk-") ||
		strings.Contains(v, "hf_") ||
		urlBasicAuthRe.MatchString(v)
}
