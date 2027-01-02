package recipe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/machine/topo"
)

func TestNormalizeV2AndExtendsProfile(t *testing.T) {
	root := t.TempDir()
	profilesDir := filepath.Join(root, "profiles")
	recipesDir := filepath.Join(root, "recipes/vllm-rdna/demo")
	if err := os.MkdirAll(profilesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(recipesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(profilesDir, "_gfx1030-kfd.yaml"), `
schema: 2
env:
  HSA_ENABLE_SDMA: "0"
  KFD_BASE: "1"
`)
	// Sidecar yaml beside env should NOT be parsed as a standalone recipe.
	writeFile(t, filepath.Join(recipesDir, "legacy.env"), "# Legacy\nHOST=127.0.0.1\nPORT=18000\nTP=1\n")
	writeFile(t, filepath.Join(recipesDir, "legacy.yaml"), "host: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\n")
	writeFile(t, filepath.Join(recipesDir, "qwen-200k.recipe.yaml"), `
schema: 2
extends: [profiles/_gfx1030-kfd]
name: Qwen 200K
status: experimental
engine:
  name: vllm-rdna
  repo: https://github.com/opengfx1030/vllm-rdna
  ref: main
  commit: deadbeef
model:
  source: org/qwen
  format: awq
  max_seq_len: 204800
  download_gb: 28.5
hardware:
  arch: [gfx1030]
  gpus: 2
  min_vram_gib_per_gpu: 24
  min_ram_gib: 64
  rocm_min: "6.4"
  topology: same_switch
  tested_gpus: [W7800]
runtime:
  default_mode: docker
  docker:
    image: localhost:5000/opengfx1030/vllm:dev
    digest: sha256:1234567890abcdef
    shm_size: 32g
    device_access: cdi
    tunableop_profile: vllm-rdna
env:
  KFD_BASE: null
args:
  tensor-parallel-size: 2
  max-model-len: 204800
  kv-cache-dtype: int8
variants:
  short:
    description: 64K variant
    args:
      max-model-len: 65536
      kv-cache-dtype: null
    env:
      HSA_ENABLE_SDMA: null
    hardware:
      gpus: 1
`)
	s := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	s.loadCommunityDir(root)
	if len(s.Errors) > 0 {
		t.Fatalf("unexpected load errors: %+v", s.Errors)
	}
	if _, ok := s.Recipes["legacy"]; !ok {
		t.Fatalf("missing legacy env recipe")
	}
	r, err := s.Resolve("qwen-200k")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if r.Engine != "vllm" {
		t.Errorf("Engine = %q, want vllm", r.Engine)
	}
	if r.EnginePin == nil || r.EnginePin.Commit != "deadbeef" {
		t.Errorf("EnginePin = %+v, want commit deadbeef", r.EnginePin)
	}
	if r.Requires.GPUs != 2 || r.Requires.VRAMGiB != 24 || r.Requires.Topology != "same_switch" || r.Requires.ROCmMin != "6.4" || r.Requires.DownloadGB != 28.5 {
		t.Errorf("Requires = %+v", r.Requires)
	}
	neg := *r
	neg.Model.DownloadGB = -1
	if errs := Validate(&neg); len(errs) == 0 {
		t.Errorf("expected error for negative model.download_gb")
	}
	if r.Container == nil || r.Container.Digest != "sha256:1234567890abcdef" || r.Container.ShmSize != "32g" {
		t.Errorf("Container = %+v", r.Container)
	}
	if r.Env["HSA_ENABLE_SDMA"] != "0" {
		t.Errorf("expected inherited HSA_ENABLE_SDMA=0, got %v", r.Env["HSA_ENABLE_SDMA"])
	}
	if v, present := r.Env["KFD_BASE"]; !present || v != nil {
		t.Errorf("expected KFD_BASE unset marker nil, got present=%v val=%v", present, v)
	}
	if errs := Validate(r); len(errs) > 0 {
		t.Fatalf("Validate failed: %v", errs)
	}

	// Listing exposes v2 metadata.
	listing := List(s, Host{GPUs: []gpu.GPU{{HIPIndex: 0, GFX: "gfx1030", VRAMBytes: 32 << 30}, {HIPIndex: 1, GFX: "gfx1030", VRAMBytes: 32 << 30}}}, true)
	var entry *ListEntry
	for i := range listing.Recipes {
		if listing.Recipes[i].ID == "qwen-200k" {
			entry = &listing.Recipes[i]
		}
	}
	if entry == nil {
		t.Fatalf("qwen-200k missing from listing: %+v", listing)
	}
	if entry.Schema != 2 || entry.MaxSeqLen != 204800 || entry.ContextTier != "200K" ||
		entry.EngineCommit != "deadbeef" || entry.ImageDigest != "sha256:1234567890abcdef" ||
		len(entry.Variants) != 1 || entry.Variants[0] != "short" {
		t.Errorf("unexpected ListEntry metadata: %+v", entry)
	}

	// BuildPlan pins digest by default, respects --latest, and warns on multi-switch topology.
	tp := &topo.Topology{
		Nodes: []topo.Node{{HIPIndex: 0, Switch: "sw0"}, {HIPIndex: 1, Switch: "sw1"}},
		Pairs: []topo.Pair{{A: 0, B: 1, Class: topo.ClassPHB, P2P: false}},
	}
	p, err := BuildPlan(r, PlanOptions{
		Mode: ModeContainer,
		GPUs: []gpu.GPU{{HIPIndex: 0, GFX: "gfx1030", VRAMBytes: 32 << 30}, {HIPIndex: 1, GFX: "gfx1030", VRAMBytes: 32 << 30}},
		Topo: tp,
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if p.Image != "localhost:5000/opengfx1030/vllm@sha256:1234567890abcdef" {
		t.Errorf("Image = %q, want pinned digest", p.Image)
	}
	if p.ImageDigest != "sha256:1234567890abcdef" || p.EngineCommit != "deadbeef" {
		t.Errorf("ImageDigest/EngineCommit = %q/%q", p.ImageDigest, p.EngineCommit)
	}
	if !strings.Contains(strings.Join(p.Warnings, "\n"), "same_switch") {
		t.Errorf("expected same_switch warning, got %v", p.Warnings)
	}

	pLatest, err := BuildPlan(r, PlanOptions{
		Mode:         ModeContainer,
		UseLatestTag: true,
		GPUs:         []gpu.GPU{{HIPIndex: 0, GFX: "gfx1030", VRAMBytes: 32 << 30}, {HIPIndex: 1, GFX: "gfx1030", VRAMBytes: 32 << 30}},
	})
	if err != nil {
		t.Fatalf("BuildPlan --latest: %v", err)
	}
	if pLatest.Image != "localhost:5000/opengfx1030/vllm:dev" || pLatest.ImageDigest != "" {
		t.Errorf("UseLatestTag image = %q digest=%q", pLatest.Image, pLatest.ImageDigest)
	}
	if !strings.Contains(strings.Join(pLatest.Warnings, "\n"), "--latest") {
		t.Errorf("expected --latest warning, got %v", pLatest.Warnings)
	}

	// ApplyVariant merges values and supports null deletions + hardware override.
	rv, err := ApplyVariant(r, "short")
	if err != nil {
		t.Fatalf("ApplyVariant: %v", err)
	}
	if n, _ := toInt(rv.Args["max-model-len"]); n != 65536 {
		t.Errorf("variant max-model-len = %v, want 65536", rv.Args["max-model-len"])
	}
	if _, exists := rv.Args["kv-cache-dtype"]; exists {
		t.Errorf("expected kv-cache-dtype deleted by null")
	}
	if v, exists := rv.Env["HSA_ENABLE_SDMA"]; !exists || v != nil {
		t.Errorf("expected HSA_ENABLE_SDMA unset marker nil, got exists=%v v=%v", exists, v)
	}
	if rv.Requires.GPUs != 1 {
		t.Errorf("variant Requires.GPUs = %d, want 1", rv.Requires.GPUs)
	}
	if _, err := ApplyVariant(r, "missing"); err == nil {
		t.Errorf("expected error for unknown variant")
	}

	// ExportV2YAML emits id, omits v1-only top-level keys, and round-trips cleanly.
	r.Priority = 42
	r.Tags = []string{"demo"}
	yb, err := ExportV2YAML(r)
	if err != nil {
		t.Fatalf("ExportV2YAML: %v", err)
	}
	yStr := string(yb)
	if !strings.Contains(yStr, "id: qwen-200k") {
		t.Errorf("ExportV2YAML missing id:\n%s", yStr)
	}
	for _, forbidden := range []string{"\npriority:", "\ntags:", "\nrequires:"} {
		if strings.Contains(yStr, forbidden) {
			t.Errorf("ExportV2YAML should omit v1 key %q:\n%s", strings.TrimSpace(forbidden), yStr)
		}
	}
	reparsed, err := Parse("qwen-200k.recipe.yaml", yb)
	if err != nil {
		t.Fatalf("re-parse ExportV2YAML: %v\n%s", err, yStr)
	}
	if reparsed.Schema != 2 || reparsed.Engine != "vllm" || reparsed.Container == nil || reparsed.Container.Digest != "sha256:1234567890abcdef" {
		t.Errorf("unexpected reparsed v2 recipe: %+v", reparsed.Spec)
	}
}

func TestPinnedImageAndContextTierAndScrubEnv(t *testing.T) {
	cases := []struct {
		image, digest, want string
	}{
		{"ghcr.io/org/img:v1", "sha256:abc", "ghcr.io/org/img@sha256:abc"},
		{"localhost:5000/org/img:v1", "sha256:abc", "localhost:5000/org/img@sha256:abc"},
		{"localhost:5000/org/img", "abc", "localhost:5000/org/img@sha256:abc"},
		{"ghcr.io/org/img:v1@sha256:old", "sha256:new", "ghcr.io/org/img@sha256:new"},
		{"ghcr.io/org/img:v1", "", "ghcr.io/org/img:v1"},
		{"", "sha256:abc", ""},
	}
	for _, tc := range cases {
		if got := PinnedImage(tc.image, tc.digest); got != tc.want {
			t.Errorf("PinnedImage(%q, %q) = %q, want %q", tc.image, tc.digest, got, tc.want)
		}
	}

	if ContextTier(262144) != "262K+" || ContextTier(204800) != "200K" ||
		ContextTier(131072) != "128K" || ContextTier(65536) != "64K" || ContextTier(32768) != "" {
		t.Errorf("ContextTier mismatch")
	}

	scrubbed := ScrubEnv(map[string]string{
		"HF_TOKEN":               "secret",
		"OPENAI_API_KEY":         "secret",
		"CUSTOM_SECRET_VALUE":    "secret",
		"DB_PASSWORD":            "secret",
		"SESSION_COOKIE":         "secret",
		"AUTHORIZATION":          "xyz",
		"SERVICE_AUTH":           "xyz",
		"BEARER":                 "xyz",
		"AWS_CREDENTIALS":        "xyz",
		"PASSWD":                 "xyz",
		"DB_PASS":                "xyz",
		"SVC_APIKEY":             "xyz",
		"HFTOKEN":                "xyz",
		"AUTHTOKEN":              "xyz",
		"DATABASE_URL":           "postgres://u@h/db",
		"PG_DSN":                 "host=x",
		"VAL_BEARER":             "Bearer abc123",
		"VAL_BASIC":              "https://user:pass@example.com/api",
		"VAL_SK":                 "sk-proj-1234",
		"VAL_HF":                 "hf_abcdef1234",
		"TOKENIZERS_PARALLELISM": "false",
		"HSA_ENABLE_SDMA":        "0",
		"VLLM_RDNA_FAST_DECODE":  "1",
	})
	if len(scrubbed) != 3 || scrubbed["HSA_ENABLE_SDMA"] != "0" || scrubbed["VLLM_RDNA_FAST_DECODE"] != "1" || scrubbed["TOKENIZERS_PARALLELISM"] != "false" {
		t.Errorf("unexpected ScrubEnv result: %+v", scrubbed)
	}
}
