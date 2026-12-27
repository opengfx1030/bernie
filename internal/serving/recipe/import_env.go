package recipe

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
	l := s.newLayer()
	profilesDir := filepath.Join(root, "profiles")
	if isDir(profilesDir) {
		_ = filepath.WalkDir(profilesDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
				return nil
			}
			if d.IsDir() || !isRecipeFile(p) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
				return nil
			}
			r, err := Parse(p, b)
			if err != nil {
				s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
				return nil
			}
			r.Fragment = true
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
	recipesDir := filepath.Join(root, "recipes")
	if !isDir(recipesDir) {
		return
	}
	images := parseEnginesLock(filepath.Join(root, "engines.lock"))
	_ = filepath.WalkDir(recipesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
			return nil
		}
		if d.IsDir() {
			return nil
		}
		var r *Recipe
		var parseErr error
		switch {
		case strings.HasSuffix(p, ".recipe.yaml") || strings.HasSuffix(p, ".recipe.yml"):
			b, readErr := os.ReadFile(p)
			if readErr != nil {
				s.Errors = append(s.Errors, LoadError{Source: p, Err: readErr.Error()})
				return nil
			}
			r, parseErr = Parse(p, b)
		case filepath.Ext(p) == ".env":
			r, parseErr = importEnvRecipe(recipesDir, p, images)
		default:
			return nil
		}
		if parseErr != nil {
			s.Errors = append(s.Errors, LoadError{Source: p, Err: parseErr.Error()})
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
