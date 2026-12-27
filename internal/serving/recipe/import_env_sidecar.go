package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func importSidecarYAML(r *Recipe, path string, env, defaults map[string]string, radiance bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	v, err := parseYAML([]byte(expandPlaceholders(string(b), env, defaults)))
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: expected a YAML map", filepath.Base(path))
	}
	cardCount := 0
	if !radiance {
		for k, val := range doc {
			setImportedArg(r, k, val)
		}
	} else {
		if srv, ok := doc["server"].(map[string]any); ok {
			if h := srv["host"]; h != nil {
				r.Args["host"] = scalarString(h)
			}
			if p := srv["port"]; p != nil {
				setImportedArg(r, "port", p)
			}
		}
		if cards, ok := doc["cards"].([]any); ok && len(cards) > 0 {
			cardCount = len(cards)
			parts := make([]string, len(cards))
			for i, c := range cards {
				parts[i] = scalarString(c)
			}
			r.Args["cards"] = strings.Join(parts, ",")
		}
		if models, ok := doc["models"].(map[string]any); ok {
			if names := sortedKeys(models); len(names) > 0 {
				if r.Model.ServedName == "" {
					r.Model.ServedName = names[0]
				}
				if mc, ok := models[names[0]].(map[string]any); ok {
					for k, val := range mc {
						if k == "tp" {
							k = "tensor-parallel-size"
						}
						setImportedArg(r, k, val)
					}
				}
			}
		}
	}
	r.Requires.GPUs = inferGPUs(env, r.Args, cardCount)
	return nil
}

func importHix2Args(r *Recipe, path string, env, defaults map[string]string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var toks []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			toks = append(toks, expandPlaceholders(line, env, defaults))
		}
	}
	i := 0
	for i < len(toks) && !strings.HasPrefix(toks[i], "--") {
		i++
	}
	if i > 0 {
		r.Command = append([]string{"hix2"}, toks[:i]...)
	}
	for i < len(toks) {
		tok := toks[i]
		i++
		if !strings.HasPrefix(tok, "--") {
			continue
		}
		flag, val := strings.TrimPrefix(tok, "--"), any(true)
		if i < len(toks) && !strings.HasPrefix(toks[i], "--") {
			val = toks[i]
			i++
		}
		if flag == "arch" && archPattern.MatchString(scalarString(val)) {
			r.Requires.Arch = []string{scalarString(val)}
		}
		setImportedArg(r, flag, val)
	}
	n := countCSV(env["GPUS"])
	if n == 0 {
		n = countCSV(scalarString(r.Args["gpus"]))
	}
	r.Requires.GPUs = inferGPUs(env, r.Args, n)
	return nil
}

func setImportedArg(r *Recipe, k string, val any) {
	switch k {
	case "model":
		if s := scalarString(val); s != "" {
			r.Model.Source = s
		}
	case "served-model-name":
		if s := scalarString(val); s != "" {
			r.Model.ServedName = s
		}
	case "revision":
		if s := scalarString(val); s != "" {
			r.Model.Revision = s
		}
	default:
		if !argPattern.MatchString(k) {
			return
		}
		if intArgKeys[k] {
			if n, ok := toInt(val); ok {
				r.Args[k] = json.Number(strconv.Itoa(n))
				return
			}
		}
		r.Args[k] = val
	}
}

func expandPlaceholders(s string, env, defaults map[string]string) string {
	return placeholderRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		if v, ok := env[sub[1]]; ok && v != "" {
			return v
		}
		if sub[2] != "" && defaults[sub[1]] == "" {
			defaults[sub[1]] = sub[2]
		}
		return "${" + sub[1] + "}"
	})
}

func inferGPUs(env map[string]string, args map[string]any, fallback int) int {
	if n, ok := worldSize(args); ok && n > 0 {
		return n
	}
	tp, _ := strconv.Atoi(env["TP"])
	pp, _ := strconv.Atoi(env["PP"])
	if tp > 0 && pp > 0 {
		return tp * pp
	}
	if tp > 0 {
		return tp
	}
	if fallback > 0 {
		return fallback
	}
	return 1
}

func countCSV(s string) int {
	n := 0
	for _, p := range strings.Split(s, ",") {
		if strings.TrimSpace(p) != "" {
			n++
		}
	}
	return n
}
