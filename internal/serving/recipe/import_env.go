package recipe

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	placeholderRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)
	nonIDRe       = regexp.MustCompile(`[^a-z0-9._-]+`)
	intArgKeys    = map[string]bool{
		"port": true, "tensor-parallel-size": true,
		"pipeline-parallel-size": true, "data-parallel-size": true,
	}
	communityControlKeys = map[string]bool{
		"SERVED_NAME": true, "HOST": true, "PORT": true, "TP": true, "PP": true,
		"CARDS": true, "GPUS": true, "SERVE_ENTRY": true, "TUNED_CONFIG": true,
		"PP_PARTITION": true, "REQUIRED_VARS": true, "PLE": true, "PCI_BUSES": true,
		"RUST_FRONTEND": true, "TOKENIZER_COMPAT": true, "TUNABLEOP_PREFER": true,
	}
)

func (s *Set) loadCommunityDir(root string) {
	recipesDir := filepath.Join(root, "recipes")
	if !isDir(recipesDir) {
		return
	}
	images, l := parseEnginesLock(filepath.Join(root, "engines.lock")), s.newLayer()
	_ = filepath.WalkDir(recipesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
			return nil
		}
		if d.IsDir() || filepath.Ext(p) != ".env" {
			return nil
		}
		r, err := importEnvRecipe(recipesDir, p, images)
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
			return nil
		}
		if first, dup := l.seen[r.ID]; dup {
			s.Errors = append(s.Errors, LoadError{
				Source: p, Err: fmt.Sprintf("duplicate recipe id %q: also defined in %s", r.ID, first),
			})
			return nil
		}
		l.seen[r.ID], s.Recipes[r.ID] = p, r
		return nil
	})
}

func parseEnginesLock(p string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if f := strings.Split(line, "\t"); len(f) >= 4 && f[0] != "" && f[3] != "" {
			out[strings.TrimSpace(f[0])] = strings.TrimSpace(f[3])
		}
	}
	return out
}

func parseEnvFile(b []byte) (string, map[string]string, error) {
	vals := map[string]string{}
	var desc []string
	seenData := false
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for i := 1; sc.Scan(); i++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if !seenData {
				if c := strings.TrimSpace(strings.TrimPrefix(line, "#")); c != "" {
					desc = append(desc, c)
				}
			}
			continue
		}
		seenData = true
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return "", nil, fmt.Errorf("line %d: expected KEY=VALUE", i)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if !varPattern.MatchString(k) {
			return "", nil, fmt.Errorf("line %d: invalid key %q", i, k)
		}
		vals[k] = v
	}
	return strings.Join(desc, " "), vals, sc.Err()
}

func importEnvRecipe(recipesDir, envPath string, images map[string]string) (*Recipe, error) {
	rel, err := filepath.Rel(recipesDir, envPath)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 {
		return nil, fmt.Errorf("expected recipes/<engine>/.../<name>.env, got %s", rel)
	}
	dirEngine := parts[0]
	var family, modelDir string
	if len(parts) >= 3 {
		family = parts[1]
	}
	if len(parts) >= 4 {
		modelDir = parts[2]
	}
	stem := strings.TrimSuffix(filepath.Base(envPath), ".env")
	eb, err := os.ReadFile(envPath)
	if err != nil {
		return nil, err
	}
	desc, vals, err := parseEnvFile(eb)
	if err != nil {
		return nil, err
	}
	name := stem
	if modelDir != "" {
		name = modelDir + " (" + stem + ")"
	}
	id := strings.Trim(nonIDRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(stem)), "-"), "-")
	if id == "" {
		id = "recipe"
	}
	r := &Recipe{
		ID: id, Source: envPath,
		Spec: Spec{
			Schema: 1, Name: name, Description: desc, Status: "reference",
			Model:    Model{Source: "${MODEL}", ServedName: vals["SERVED_NAME"]},
			Requires: Requires{Arch: []string{"gfx1030"}, GPUs: 1},
			Inputs:   map[string]Input{}, Env: map[string]any{}, Args: map[string]any{},
		},
	}
	if img := images[dirEngine]; img != "" {
		r.Container = &Container{Image: img}
	}
	for _, t := range []string{dirEngine, family, modelDir} {
		if t != "" {
			r.Tags = append(r.Tags, strings.ToLower(t))
		}
	}
	for _, rv := range strings.Fields(vals["REQUIRED_VARS"]) {
		if varPattern.MatchString(rv) {
			r.Inputs[rv] = Input{
				Description: rv, Required: true,
				Path: strings.HasSuffix(rv, "_DIR") || strings.HasSuffix(rv, "_PATH"),
			}
		}
	}
	for k, v := range vals {
		if !communityControlKeys[k] {
			r.Env[k] = v
		}
	}
	defaults, base := map[string]string{}, strings.TrimSuffix(envPath, ".env")
	switch dirEngine {
	case "vllm-rdna":
		r.Engine, r.Entrypoint = "vllm", "cli"
		if ep := vals["SERVE_ENTRY"]; ep == "cli" || ep == "api" {
			r.Entrypoint = ep
		}
		if vals["TUNED_CONFIG"] == "1" {
			r.Env["VLLM_TUNED_CONFIG_FOLDER"] = ImageTunedMoE
		}
		if pp := vals["PP_PARTITION"]; pp != "" {
			r.Env["VLLM_PP_LAYER_PARTITION"] = pp
		}
		if vals["RUST_FRONTEND"] == "1" {
			r.Env["VLLM_USE_RUST_FRONTEND"] = "1"
		}
		err = importSidecarYAML(r, base+".yaml", vals, defaults, false)
	case "radiance":
		r.Engine, r.Entrypoint, r.Command = "radiance", "command", []string{"radiance"}
		err = importSidecarYAML(r, base+".yaml", vals, defaults, true)
	case "hix2":
		r.Engine, r.Entrypoint, r.Command = "hix2", "command", []string{"hix2", "serve"}
		err = importHix2Args(r, base+".args", vals, defaults)
	default:
		return nil, fmt.Errorf("unsupported community engine %q", dirEngine)
	}
	if err != nil {
		return nil, err
	}
	for _, ref := range refs(r) {
		if _, ok := r.Inputs[ref.name]; ok || !varPattern.MatchString(ref.name) {
			continue
		}
		if def, ok := defaults[ref.name]; ok {
			r.Inputs[ref.name] = Input{Default: def}
			continue
		}
		in := Input{Required: true, Path: strings.HasSuffix(ref.name, "_DIR") || strings.HasSuffix(ref.name, "_PATH")}
		if ref.name == "MODEL" {
			in.Description = "Path to model checkpoint or Hugging Face repo id"
		}
		r.Inputs[ref.name] = in
	}
	if len(r.Env) == 0 {
		r.Env = nil
	}
	r.doc = docOf(r)
	return r, nil
}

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
