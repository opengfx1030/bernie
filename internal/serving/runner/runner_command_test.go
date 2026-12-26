package runner

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/opengfx1030/bernie/internal/machine/host"
	"github.com/opengfx1030/bernie/internal/serving/recipe"
)

func TestCommandRecipeHostContainerAndCompose(t *testing.T) {
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "fake-hix2")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("BERNIE_CACHE_DIR", t.TempDir())

	p := &recipe.Plan{
		Recipe:     "hix2-serve",
		Name:       "hix2-run",
		Mode:       recipe.ModeHost,
		Entrypoint: "command",
		Engine:     "hix2",
		Command:    []string{"fake-hix2", "serve"},
		Args:       []string{"--host", "127.0.0.1", "--model", "/m", "--port", "8000"},
		Env:        map[string]string{"FOO": "bar", "PRICE": "$5"},
		Unset:      []string{"DROP_ME"},
	}

	// Host mode runs without a venv and skips vLLM cache/LD_LIBRARY_PATH injection.
	argv, env, err := HostCommand(p, "")
	if err != nil {
		t.Fatalf("HostCommand: %v", err)
	}
	wantArgv := []string{bin, "serve", "--host", "127.0.0.1", "--model", "/m", "--port", "8000"}
	if !reflect.DeepEqual(argv, wantArgv) {
		t.Errorf("argv = %q, want %q", argv, wantArgv)
	}
	if !reflect.DeepEqual(env, []string{"FOO=bar", "PRICE=$5"}) {
		t.Errorf("env = %q", env)
	}

	// Absolute path works; missing binary reports clear error.
	pAbs := *p
	pAbs.Command = []string{bin, "serve"}
	if got, _, err := HostCommand(&pAbs, ""); err != nil || !reflect.DeepEqual(got, wantArgv) {
		t.Errorf("abs HostCommand = %q, %v", got, err)
	}
	nonExec := filepath.Join(binDir, "noexec")
	if err := os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pNoExec := *p
	pNoExec.Command = []string{nonExec}
	if _, _, err := HostCommand(&pNoExec, ""); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Errorf("non-exec err = %v", err)
	}
	pMiss := *p
	pMiss.Command = []string{"definitely-missing-bin"}
	if _, _, err := HostCommand(&pMiss, ""); err == nil || !strings.Contains(err.Error(), `binary "definitely-missing-bin" not found on PATH`) {
		t.Errorf("missing err = %v", err)
	}

	// Container mode uses --entrypoint p.Command[0] followed by image, Command[1:]..., Args...
	pCtr := *p
	pCtr.Mode = recipe.ModeContainer
	pCtr.Image = "hix2:latest"
	pCtr.ShmSize = "16g"
	gotCtr := ContainerCommand(&pCtr, host.Engine{Name: "docker"}, "", "")
	epIdx := -1
	for i, a := range gotCtr {
		if a == "--entrypoint" {
			epIdx = i
			break
		}
	}
	if epIdx < 0 {
		t.Fatalf("missing --entrypoint in %q", gotCtr)
	}
	wantFromEP := []string{"--entrypoint", "fake-hix2", "hix2:latest", "serve", "--host", "127.0.0.1", "--model", "/m", "--port", "8000"}
	if !reflect.DeepEqual(gotCtr[epIdx:], wantFromEP) {
		t.Errorf("container tail = %q, want %q", gotCtr[epIdx:], wantFromEP)
	}

	// Compose sets entrypoint to p.Command and command to p.Args.
	b, err := Compose(&pCtr, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Services map[string]struct {
			Entrypoint []string `yaml:"entrypoint"`
			Command    []string `yaml:"command"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	svc := doc.Services["vllm"]
	if !reflect.DeepEqual(svc.Entrypoint, []string{"fake-hix2", "serve"}) {
		t.Errorf("compose entrypoint = %q", svc.Entrypoint)
	}
	if !reflect.DeepEqual(svc.Command, []string{"--host", "127.0.0.1", "--model", "/m", "--port", "8000"}) {
		t.Errorf("compose command = %q", svc.Command)
	}
}
