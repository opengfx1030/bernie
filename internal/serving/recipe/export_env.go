package recipe

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ExportYAML renders a resolved recipe as schema-1 YAML with extends removed.
func ExportYAML(r *Recipe) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("recipe is nil")
	}
	return yaml.Marshal(yamlSafe(docOf(r)))
}

func yamlSafe(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, x := range t {
			m[k] = yamlSafe(x)
		}
		return m
	case []any:
		l := make([]any, len(t))
		for i, x := range t {
			l[i] = yamlSafe(x)
		}
		return l
	}
	return v
}

// ExportEnvBundle exports a resolved recipe as an opengfx1030/recipes .env
// plus its sibling .yaml (vllm-rdna/radiance) or .args (hix2) sidecar.
func ExportEnvBundle(r *Recipe) (string, string, string) {
	if r == nil {
		return "", ".yaml", ""
	}
	var env, side strings.Builder
	for _, s := range []string{r.Name, r.Description} {
		if s != "" {
			env.WriteString("# " + strings.ReplaceAll(s, "\n", " ") + "\n")
		}
	}
	arg := func(k, def string) string {
		if s := scalarString(r.Args[k]); s != "" {
			return s
		}
		return def
	}
	idx := func(n int, sep string) string {
		p := make([]string, max(n, 1))
		for i := range p {
			p[i] = strconv.Itoa(i)
		}
		return strings.Join(p, sep)
	}
	host, port := arg("host", "127.0.0.1"), arg("port", strconv.Itoa(DefaultPort))
	tp, served, skip := arg("tensor-parallel-size", strconv.Itoa(max(r.Requires.GPUs, 1))), r.Model.ServedName, map[string]bool{}
	writeEnv := func() {
		for _, k := range sortedKeys(r.Env) {
			if !skip[k] && r.Env[k] != nil {
				fmt.Fprintf(&env, "%s=%s\n", k, scalarString(r.Env[k]))
			}
		}
	}
	lit := func(v any) string {
		switch t := v.(type) {
		case bool, int, int64, float64:
			return scalarString(t)
		case map[string]any, []any:
			if j, err := compactJSON(t); err == nil {
				return strconv.Quote(j)
			}
		}
		return strconv.Quote(scalarString(v))
	}
	writeYAML := func(indent string, omit ...string) {
		om := map[string]bool{}
		for _, o := range omit {
			om[o] = true
		}
		for _, k := range sortedKeys(r.Args) {
			if !om[k] && r.Args[k] != nil {
				fmt.Fprintf(&side, "%s%s: %s\n", indent, k, lit(r.Args[k]))
			}
		}
	}
	switch r.Engine {
	case "hix2":
		fmt.Fprintf(&env, "HOST=%s\nPORT=%s\nGPUS=%s\n", host, port, arg("gpus", idx(r.Requires.GPUs, ",")))
		writeEnv()
		sub, src := "serve", r.Model.Source
		if len(r.Command) >= 2 && r.Command[1] != "" {
			sub = r.Command[1]
		}
		if src == "" {
			src = "${MODEL}"
		}
		fmt.Fprintf(&side, "%s\n--model\n%s\n--host\n${HOST}\n--port\n${PORT}\n--gpus\n${GPUS}\n", sub, src)
		if served != "" {
			fmt.Fprintf(&side, "--served-model-name\n%s\n", served)
		}
		for _, k := range sortedKeys(r.Args) {
			if k == "model" || k == "host" || k == "port" || k == "gpus" || k == "served-model-name" {
				continue
			}
			switch v := r.Args[k].(type) {
			case nil:
			case bool:
				if v {
					fmt.Fprintf(&side, "--%s\n", k)
				}
			case map[string]any, []any:
				if j, err := compactJSON(v); err == nil {
					fmt.Fprintf(&side, "--%s\n%s\n", k, j)
				}
			default:
				fmt.Fprintf(&side, "--%s\n%s\n", k, scalarString(v))
			}
		}
		return env.String(), ".args", side.String()
	case "radiance":
		if served == "" {
			served = "model"
		}
		cards := strings.TrimSpace(scalarString(r.Args["cards"]))
		if cards == "" {
			tpN, _ := strconv.Atoi(tp)
			cards = idx(max(tpN, r.Requires.GPUs), ", ")
		} else {
			cards = strings.Join(strings.Fields(strings.ReplaceAll(cards, ",", " ")), ", ")
		}
		fmt.Fprintf(&env, "SERVED_NAME=%s\nHOST=%s\nPORT=%s\nTP=%s\nCARDS=%s\n", served, host, port, tp, cards)
		writeEnv()
		fmt.Fprintf(&side, "server:\n  host: \"${HOST}\"\n  port: ${PORT}\ncards: [${CARDS}]\nmodels:\n  ${SERVED_NAME}:\n    model: \"${MODEL}\"\n    tp: ${TP}\n")
		writeYAML("    ", "host", "port", "cards", "tensor-parallel-size", "model", "served-model-name")
		return env.String(), ".yaml", side.String()
	default:
		if served != "" {
			fmt.Fprintf(&env, "SERVED_NAME=%s\n", served)
		}
		fmt.Fprintf(&env, "HOST=%s\nPORT=%s\nTP=%s\nPP=%s\n", host, port, tp, arg("pipeline-parallel-size", "1"))
		if r.Entrypoint == "cli" || r.Entrypoint == "api" {
			fmt.Fprintf(&env, "SERVE_ENTRY=%s\n", r.Entrypoint)
		}
		for _, kv := range [][2]string{{"VLLM_TUNED_CONFIG_FOLDER", "TUNED_CONFIG=1"}, {"VLLM_PP_LAYER_PARTITION", "PP_PARTITION="}, {"VLLM_USE_RUST_FRONTEND", "RUST_FRONTEND=1"}} {
			v := scalarString(r.Env[kv[0]])
			if (kv[0] == "VLLM_TUNED_CONFIG_FOLDER" && v == ImageTunedMoE) || (kv[0] == "VLLM_USE_RUST_FRONTEND" && v == "1") {
				env.WriteString(kv[1] + "\n")
				skip[kv[0]] = true
			} else if kv[0] == "VLLM_PP_LAYER_PARTITION" && v != "" {
				env.WriteString(kv[1] + v + "\n")
				skip[kv[0]] = true
			}
		}
		var req []string
		for _, k := range sortedKeys(r.Inputs) {
			if k != "MODEL" && r.Inputs[k].Required {
				req = append(req, k)
			}
		}
		if len(req) > 0 {
			fmt.Fprintf(&env, "REQUIRED_VARS=%s\n", strings.Join(req, " "))
		}
		writeEnv()
		if served != "" {
			side.WriteString("served-model-name: \"${SERVED_NAME}\"\n")
		}
		side.WriteString("host: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\n")
		if _, hasPP := r.Args["pipeline-parallel-size"]; hasPP {
			side.WriteString("pipeline-parallel-size: ${PP}\n")
		}
		writeYAML("", "host", "port", "tensor-parallel-size", "pipeline-parallel-size", "served-model-name", "model")
		return env.String(), ".yaml", side.String()
	}
}
