package recipe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const realRecipesDir = "/Users/kletorch/Projects/infrastructure/gfx1030_optimized/vllm-recipes"

func TestImportRealRecipesAll55Validate(t *testing.T) {
	if _, err := os.Stat(filepath.Join(realRecipesDir, "recipes")); err != nil {
		t.Skipf("real vllm-recipes checkout not present at %s: %v", realRecipesDir, err)
	}
	s := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	s.loadCommunityDir(realRecipesDir)
	for _, e := range s.Errors {
		t.Errorf("load error %s: %s", e.Source, e.Err)
	}
	if got := len(s.IDs(false)); got < 55 {
		t.Fatalf("loaded %d launchable recipes, want >= 55", got)
	}
	engines := map[string]int{}
	for _, id := range s.IDs(false) {
		r, err := s.Resolve(id)
		if err != nil {
			t.Errorf("resolve %s: %v", id, err)
			continue
		}
		engines[r.Engine]++
		if errs := Validate(r); len(errs) > 0 {
			t.Errorf("validate %s (%s): %v", id, r.Source, errs)
		}
		if r.Container == nil || r.Container.Image == "" {
			t.Errorf("%s: expected container image from engines.lock", id)
		}
		y, err := ExportYAML(r)
		if err != nil {
			t.Errorf("ExportYAML %s: %v", id, err)
			continue
		}
		parsed, err := Parse(id+".yaml", y)
		if err != nil {
			t.Errorf("re-parse ExportYAML %s: %v\n%s", id, err, string(y))
			continue
		}
		if errs := Validate(parsed); len(errs) > 0 {
			t.Errorf("re-validate ExportYAML %s: %v", id, errs)
		}
	}
	t.Logf("validated %d recipes across engines: %v", len(s.Recipes), engines)
}

func TestExportEnvBundleRoundTrip(t *testing.T) {
	cases := []struct {
		name     string
		dir      string
		envBody  string
		sideExt  string
		sideBody string
		wantEng  string
		wantGPUs int
	}{
		{
			name:     "vllm-rdna",
			dir:      "recipes/vllm-rdna/qwen4exp/ModelA",
			envBody:  "# Sample vLLM\nSERVED_NAME=model-a\nHOST=127.0.0.1\nPORT=18096\nTP=2\nPP=2\nSERVE_ENTRY=api\nTUNED_CONFIG=1\nPP_PARTITION=24,24\nRUST_FRONTEND=1\nVLLM_RDNA_AR=1\nREQUIRED_VARS=EXTRA_DIR\n",
			sideExt:  ".yaml",
			sideBody: "served-model-name: \"${SERVED_NAME}\"\nhost: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\npipeline-parallel-size: ${PP}\ndtype: \"float16\"\nenable-prefix-caching: true\nmax-model-len: \"65536\"\nextra-dir: \"${EXTRA_DIR}\"\n",
			wantEng:  "vllm",
			wantGPUs: 4,
		},
		{
			name:     "radiance",
			dir:      "recipes/radiance/qwen4exp/ModelB",
			envBody:  "# Sample radiance\nSERVED_NAME=model-b\nHOST=0.0.0.0\nPORT=18310\nTP=4\nCARDS=0, 1, 2, 3\n",
			sideExt:  ".yaml",
			sideBody: "server:\n  host: \"${HOST}\"\n  port: ${PORT}\ncards: [${CARDS}]\nmodels:\n  ${SERVED_NAME}:\n    model: \"${MODEL}\"\n    tp: ${TP}\n    max-model-len: 131072\n    kv-cache-dtype: i8\n    draft-coupling: true\n",
			wantEng:  "radiance",
			wantGPUs: 4,
		},
		{
			name:     "hix2",
			dir:      "recipes/hix2/qwen4exp/ModelC",
			envBody:  "# Sample hix2\nHOST=127.0.0.1\nPORT=18320\nGPUS=0,1\n",
			sideExt:  ".args",
			sideBody: "serve\n--model\n${MODEL}\n--host\n${HOST}\n--port\n${PORT}\n--gpus\n${GPUS}\n--served-model-name\nmodel-c\n--kv-cache\nint8\n--arch\ngfx1030\n",
			wantEng:  "hix2",
			wantGPUs: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, filepath.FromSlash(tc.dir))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "sample.env"), tc.envBody)
			writeFile(t, filepath.Join(dir, "sample"+tc.sideExt), tc.sideBody)
			s := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
			s.loadCommunityDir(root)
			if len(s.Errors) > 0 {
				t.Fatalf("load errors: %v", s.Errors)
			}
			r := s.Recipes["sample"]
			if r == nil {
				t.Fatal("missing sample recipe")
			}
			if r.Engine != tc.wantEng || r.Requires.GPUs != tc.wantGPUs {
				t.Fatalf("got engine=%q gpus=%d, want %q/%d", r.Engine, r.Requires.GPUs, tc.wantEng, tc.wantGPUs)
			}
			if errs := Validate(r); len(errs) > 0 {
				t.Fatalf("validate failed: %v", errs)
			}

			envOut, ext, sideOut := ExportEnvBundle(r)
			if ext != tc.sideExt {
				t.Fatalf("sidecar ext = %q, want %q", ext, tc.sideExt)
			}
			if tc.name == "vllm-rdna" {
				for _, want := range []string{"TUNED_CONFIG=1", "PP_PARTITION=24,24", "RUST_FRONTEND=1", "VLLM_RDNA_AR=1", "REQUIRED_VARS=EXTRA_DIR"} {
					if !strings.Contains(envOut, want) {
						t.Errorf("env missing %q:\n%s", want, envOut)
					}
				}
			}
			root2 := t.TempDir()
			dir2 := filepath.Join(root2, filepath.FromSlash(tc.dir))
			if err := os.MkdirAll(dir2, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir2, "sample.env"), envOut)
			writeFile(t, filepath.Join(dir2, "sample"+ext), sideOut)
			s2 := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
			s2.loadCommunityDir(root2)
			if len(s2.Errors) > 0 {
				t.Fatalf("round-trip load errors: %v\nenv:\n%s\nside:\n%s", s2.Errors, envOut, sideOut)
			}
			r2 := s2.Recipes["sample"]
			if errs := Validate(r2); len(errs) > 0 {
				t.Fatalf("round-trip validate errors: %v", errs)
			}
			if r2.Engine != r.Engine || r2.Requires.GPUs != r.Requires.GPUs || r2.Model.ServedName != r.Model.ServedName {
				t.Errorf("round-trip mismatch: got %+v / %+v, want %+v / %+v", r2.Model, r2.Requires, r.Model, r.Requires)
			}
		})
	}
}

func TestImportPlaceholderDefaultsAndEnvErrors(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "recipes/vllm-rdna/fam/Mod")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "dflash.env"), "# dflash\nHOST=127.0.0.1\nPORT=8000\nTP=1\n")
	writeFile(t, filepath.Join(dir, "dflash.yaml"), "host: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\nspeculative-config: \"{\\\"k\\\":${DRAFT_K:-3}}\"\n")
	writeFile(t, filepath.Join(dir, "bad.env"), "NOT_A_PAIR\n")

	s := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	s.loadCommunityDir(root)
	r := s.Recipes["dflash"]
	if r == nil {
		t.Fatalf("missing dflash recipe, errors=%v", s.Errors)
	}
	if got := r.Inputs["DRAFT_K"].Default; got != "3" {
		t.Errorf("DRAFT_K default = %q, want 3", got)
	}
	if errs := Validate(r); len(errs) > 0 {
		t.Errorf("validate dflash: %v", errs)
	}
	if len(s.Errors) != 1 || !strings.Contains(s.Errors[0].Source, "bad.env") {
		t.Errorf("expected 1 error for bad.env, got %v", s.Errors)
	}
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
