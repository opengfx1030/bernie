// Package harness discovers, configures, launches, stores and summarizes
// external LLM benchmark tools such as BetterBench, LIL Bench, SpecBench,
// BroodBench and QualityBench.
package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/opengfx1030/bernie/internal/support/execx"
	"github.com/opengfx1030/bernie/internal/support/paths"
)

// Tool describes an external benchmark harness bernie can launch.
// Command templates accept {url}, {model}, {out} and {tag}.
type Tool struct {
	ID          string   `json:"id" yaml:"id"`
	Name        string   `json:"name" yaml:"name"`
	Kind        string   `json:"kind" yaml:"kind"` // speed, spec, quality
	Description string   `json:"description" yaml:"description"`
	Command     []string `json:"command" yaml:"command"`
	QuickArgs   []string `json:"quick_args,omitempty" yaml:"quick_args,omitempty"`
	FallbackCmd []string `json:"fallback_cmd,omitempty" yaml:"fallback_cmd,omitempty"`
	OutputMode  string   `json:"output_mode,omitempty" yaml:"output_mode,omitempty"` // file or stdout
	FallbackOut string   `json:"-" yaml:"fallback_output_mode,omitempty"`
	InstallHint string   `json:"install_hint,omitempty" yaml:"install_hint,omitempty"`
	Parser      string   `json:"parser,omitempty" yaml:"parser,omitempty"` // betterbench, lil-bench, specbench, broodbench, qualitybench, generic
	Available   bool     `json:"available" yaml:"-"`
	ResolvedBin string   `json:"resolved_bin,omitempty" yaml:"-"`
	Source      string   `json:"source,omitempty" yaml:"-"` // builtin or user
	ResolvedCmd []string `json:"-" yaml:"-"`
	ResolvedOut string   `json:"-" yaml:"-"`
}

// builtinTools are the standard harnesses from the benchmark workflow.
func builtinTools() []Tool {
	return []Tool{
		{
			ID:          "betterbench",
			Name:        "BetterBench",
			Kind:        "speed",
			Description: "8-category single-stream decode, c=1..8 concurrency and 2K..64K cold prefill (L80 / GGZ14).",
			Command:     []string{"L80", "betterbench", "--endpoint", "{url}", "--model", "{model}", "--out", "{out}", "--dry-run"},
			QuickArgs:   []string{"--quick"},
			FallbackCmd: []string{"betterbench", "--endpoint", "{url}", "--model", "{model}", "--out", "{out}"},
			OutputMode:  "file",
			InstallHint: "Install L80 or GGZ14/BetterBench (https://github.com/GGZ14/BetterBench)",
			Parser:      "betterbench",
			Source:      "builtin",
		},
		{
			ID:          "lil-bench",
			Name:        "LIL Bench",
			Kind:        "speed",
			Description: "Sustained concurrency x context throughput matrix and cold prefill (local-inference-lab).",
			Command:     []string{"lil-bench", "run", "--profile", "standard", "--url", "{url}", "--no-upload", "--output", "{out}"},
			QuickArgs:   []string{"--profile", "quick"},
			FallbackCmd: []string{"python3", "-m", "lil_bench", "run", "--profile", "standard", "--url", "{url}", "--no-upload", "--output", "{out}"},
			OutputMode:  "file",
			InstallHint: "pip install git+https://github.com/local-inference-lab/llm-inference-bench",
			Parser:      "lil-bench",
			Source:      "builtin",
		},
		{
			ID:          "specbench",
			Name:        "SpecBench",
			Kind:        "spec",
			Description: "Coding, LiveCodeBench and knowledge-work speculative decoding suites (merveenoyan/specbench).",
			Command:     []string{"specbench", "--url", "{url}", "--model", "{model}", "--out", "{out}"},
			FallbackCmd: []string{"python3", "-m", "speculation_benchmark", "--url", "{url}", "--model", "{model}", "--out", "{out}"},
			OutputMode:  "file",
			InstallHint: "Install merveenoyan/specbench or override in ~/.config/bernie/harnesses/specbench.yaml",
			Parser:      "specbench",
			Source:      "builtin",
		},
		{
			ID:          "broodbench",
			Name:        "BroodBench",
			Kind:        "quality",
			Description: "Technical-workflow quality evaluation (external broodbench or built-in bernie bench eval).",
			Command:     []string{"broodbench", "--url", "{url}", "--model", "{model}", "--out", "{out}"},
			FallbackCmd: []string{"bernie", "bench", "eval", "--url", "{url}", "--model", "{model}", "--json"},
			OutputMode:  "file",
			FallbackOut: "stdout",
			InstallHint: "Install broodbench or keep bernie on PATH for the built-in eval suite",
			Parser:      "broodbench",
			Source:      "builtin",
		},
		{
			ID:          "qualitybench",
			Name:        "QualityBench",
			Kind:        "quality",
			Description: "Paired quality evaluation via L80 qualitybench.",
			Command:     []string{"L80", "qualitybench", "--endpoint", "{url}", "--model", "{model}", "--out", "{out}", "--no-publish", "--yes"},
			QuickArgs:   []string{"--quick"},
			OutputMode:  "file",
			InstallHint: "Install L80 (https://launch80.com)",
			Parser:      "qualitybench",
			Source:      "builtin",
		},
	}
}

// ConfigDir returns <config>/harnesses where users define or override tools.
func ConfigDir() string { return filepath.Join(paths.Config(), "harnesses") }

// lookPath and probePythonModule are replaced in tests.
var lookPath = execx.Which

var probePythonModule = func(ctx context.Context, mod string) bool {
	if execx.Which("python3") == "" {
		return false
	}
	res, err := execx.Run(ctx, 2*time.Second, "python3", "-c",
		"import importlib.util,sys; sys.exit(0 if importlib.util.find_spec(sys.argv[1]) else 1)", mod)
	return err == nil && res.OK()
}

// loadUserTools reads <config>/harnesses/*.yaml. Unreadable files are skipped.
func loadUserTools() []Tool {
	files, err := filepath.Glob(filepath.Join(ConfigDir(), "*.yaml"))
	if err != nil {
		return nil
	}
	yml, _ := filepath.Glob(filepath.Join(ConfigDir(), "*.yml"))
	files = append(files, yml...)
	sort.Strings(files)
	var out []Tool
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var t Tool
		if err := yaml.Unmarshal(data, &t); err != nil || t.ID == "" || len(t.Command) == 0 {
			continue
		}
		if t.Name == "" {
			t.Name = t.ID
		}
		if t.Kind == "" {
			t.Kind = "speed"
		}
		if t.OutputMode == "" {
			t.OutputMode = "file"
		}
		if t.Parser == "" {
			t.Parser = "generic"
		}
		t.Source = "user"
		out = append(out, t)
	}
	return out
}

func resolveCmd(ctx context.Context, cmd []string) (string, bool) {
	if len(cmd) == 0 {
		return "", false
	}
	bin := cmd[0]
	if filepath.IsAbs(bin) {
		if st, err := os.Stat(bin); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return bin, true
		}
		return "", false
	}
	resolved := lookPath(bin)
	if resolved == "" {
		return "", false
	}
	if len(cmd) >= 3 && cmd[1] == "-m" && (bin == "python3" || bin == "python") {
		if !probePythonModule(ctx, cmd[2]) {
			return "", false
		}
		return resolved + " -m " + cmd[2], true
	}
	return resolved, true
}

func detectTool(ctx context.Context, t *Tool) {
	if res, ok := resolveCmd(ctx, t.Command); ok {
		t.Available, t.ResolvedBin, t.ResolvedCmd, t.ResolvedOut = true, res, t.Command, t.OutputMode
		if t.ResolvedOut == "" {
			t.ResolvedOut = "file"
		}
		return
	}
	if res, ok := resolveCmd(ctx, t.FallbackCmd); ok {
		t.Available, t.ResolvedBin, t.ResolvedCmd = true, res, t.FallbackCmd
		if t.FallbackOut != "" {
			t.ResolvedOut = t.FallbackOut
		} else if t.OutputMode != "" {
			t.ResolvedOut = t.OutputMode
		} else {
			t.ResolvedOut = "file"
		}
	}
}

// ListTools returns built-in and user-configured harnesses with availability resolved.
func ListTools(ctx context.Context) []Tool {
	byID := map[string]Tool{}
	var order []string
	for _, t := range builtinTools() {
		byID[t.ID] = t
		order = append(order, t.ID)
	}
	for _, t := range loadUserTools() {
		if _, exists := byID[t.ID]; !exists {
			order = append(order, t.ID)
		}
		byID[t.ID] = t
	}
	out := make([]Tool, 0, len(order))
	for _, id := range order {
		t := byID[id]
		detectTool(ctx, &t)
		out = append(out, t)
	}
	return out
}

// GetTool returns the harness with the given id.
func GetTool(ctx context.Context, id string) (Tool, error) {
	for _, t := range ListTools(ctx) {
		if t.ID == id {
			return t, nil
		}
	}
	return Tool{}, fmt.Errorf("unknown benchmark harness %q (run: bernie bench tools)", id)
}
