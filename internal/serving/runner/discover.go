package runner

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opengfx1030/bernie/internal/support/execx"
)

// Found is an inference server that runs on this host, found by Discover
// (spec §8.5). Run names the run that already records it; an empty Run means
// bernie does not know the server yet and `bernie attach URL` adds it.
type Found struct {
	URL       string `json:"url"`
	Port      int    `json:"port"`
	Model     string `json:"model,omitempty"`
	Engine    string `json:"engine,omitempty"` // hix2, radiance, strata, tensorfold, vllm, llama.cpp, openai
	Source    string `json:"source"`           // process, docker, podman or port
	PID       int    `json:"pid,omitempty"`
	Container string `json:"container,omitempty"`
	Healthy   bool   `json:"healthy"`
	Metrics   bool   `json:"metrics"`
	Run       string `json:"run,omitempty"`
}

// foundArgs are the parts of an inference server command line that say where
// the server listens, what it serves and which engine it is.
type foundArgs struct {
	port   int
	model  string
	engine string
}

// parseServe reads a server command line for vLLM, radiance, hix2, strata,
// tensorfold or llama-server. ok is false for any other command.
func parseServe(argv []string) (foundArgs, bool) {
	a := foundArgs{}
	ok := false
	start := 0
	for i, arg := range argv {
		base := filepath.Base(arg)
		switch {
		case base == "vllm" && i+1 < len(argv) && argv[i+1] == "serve":
			ok, a.engine, a.port, start = true, "vllm", 8000, i+2
			if i+2 < len(argv) && !strings.HasPrefix(argv[i+2], "-") {
				a.model = argv[i+2]
			}
		case strings.Contains(arg, "vllm.entrypoints.openai.api_server"):
			ok, a.engine, a.port, start = true, "vllm", 8000, i+1
		case strings.Contains(arg, "vllm.entrypoints.cli.main") && i+1 < len(argv) && argv[i+1] == "serve":
			ok, a.engine, a.port, start = true, "vllm", 8000, i+2
			if i+2 < len(argv) && !strings.HasPrefix(argv[i+2], "-") {
				a.model = argv[i+2]
			}
		case base == "hix2" && i+1 < len(argv) && argv[i+1] == "serve":
			ok, a.engine, a.port, start = true, "hix2", 8080, i+2
		case base == "radiance" || base == "rad-server":
			if i+1 < len(argv) && isNonServeSubcmd(argv[i+1]) {
				return a, false
			}
			ok, a.engine, a.port, start = true, "radiance", 8000, i+1
		case base == "strata" || base == "strata-server" || base == "strata.py":
			if i+1 < len(argv) && isNonServeSubcmd(argv[i+1]) {
				return a, false
			}
			ok, a.engine, a.port, start = true, "strata", 18220, i+1
		case base == "server.py" && hasEngineFlag(argv[i+1:], "strata"):
			ok, a.engine, a.port, start = true, "strata", 18220, i+1
		case (base == "tensorfold" || base == "tensorfold-native" || arg == "tensorfold" || strings.HasPrefix(arg, "tensorfold.") || (i > 0 && argv[i-1] == "-m" && strings.Contains(base, "tensorfold"))) && i+1 < len(argv) && argv[i+1] == "serve":
			ok, a.engine, a.port, start = true, "tensorfold", 8080, i+2
			if i+2 < len(argv) && !strings.HasPrefix(argv[i+2], "-") {
				a.model = argv[i+2]
			}
		case base == "llama-server" || base == "llama_server":
			ok, a.engine, a.port, start = true, "llama.cpp", 8080, i+1
		}
		if ok {
			break
		}
	}
	if !ok {
		return a, false
	}
	served := ""
	for i := start; i < len(argv); i++ {
		name, val, inline := strings.Cut(argv[i], "=")
		if !inline && i+1 < len(argv) {
			val = argv[i+1]
		}
		switch name {
		case "--port", "-p":
			if n, err := strconv.Atoi(val); err == nil && n > 0 && n < 65536 {
				a.port = n
			}
		case "--model", "-m":
			a.model = val
		case "--served-model-name", "--alias", "-a":
			served = val
		case "--name":
			if a.engine == "tensorfold" {
				served = val
			}
		}
	}
	if served != "" {
		a.model = served
	}
	return a, true
}

func hasEngineFlag(args []string, want string) bool {
	for i, arg := range args {
		if arg == "--engine="+want {
			return true
		}
		if arg == "--engine" && i+1 < len(args) && args[i+1] == want {
			return true
		}
	}
	return false
}

func isEngineBin(base string) bool {
	switch base {
	case "vllm", "hix2", "radiance", "rad-server", "strata", "strata-server", "tensorfold", "tensorfold-native", "llama-server", "llama_server":
		return true
	}
	return false
}

func isNonServeSubcmd(s string) bool {
	switch s {
	case "bench", "test", "version", "help", "--help", "-h":
		return true
	}
	return false
}

// scanProcesses reads <root>/proc/*/cmdline for inference servers.
func scanProcesses(root string) []Found {
	dirs, _ := filepath.Glob(filepath.Join(root, "proc", "[0-9]*"))
	var out []Found
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "cmdline"))
		if err != nil || len(b) == 0 {
			continue
		}
		argv := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		a, ok := parseServe(argv)
		if !ok {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(d))
		out = append(out, Found{Port: a.port, Model: a.model, Engine: a.engine, Source: "process", PID: pid})
	}
	return out
}

// listContainers is `<engine> ps` with the name, the image, the command
// and the ports of every running container; tests replace it.
var listContainers = func(ctx context.Context, engine string) (string, error) {
	if execx.Which(engine) == "" {
		return "", nil
	}
	r, err := execx.Run(ctx, 5*time.Second, engine, "ps", "--no-trunc", "--format", "{{.Names}}\t{{.Image}}\t{{.Command}}\t{{.Ports}}")
	if err != nil {
		return "", err
	}
	if !r.OK() {
		return "", fmt.Errorf("%s ps: %s", engine, execx.FirstLine(r.Stderr))
	}
	return r.Stdout, nil
}

var publishRE = regexp.MustCompile(`:(\d+)->(\d+)/tcp`)

func containerPrefix(blob string) ([]string, bool) {
	switch {
	case strings.Contains(blob, "hix2"):
		return []string{"hix2"}, true
	case strings.Contains(blob, "radiance"):
		return []string{"radiance"}, true
	case strings.Contains(blob, "strata"):
		return []string{"strata"}, true
	case strings.Contains(blob, "tensorfold"):
		return []string{"tensorfold", "serve"}, true
	case strings.Contains(blob, "llama-server") || strings.Contains(blob, "llama_server") || strings.Contains(blob, "llama.cpp"):
		return []string{"llama-server"}, true
	case strings.Contains(blob, "vllm"):
		return []string{"vllm", "serve"}, true
	}
	return nil, false
}

// scanContainers finds the containers whose image or command is a known
// inference server. A published port maps to the host; a container on the
// host network listens on the port of its command.
func scanContainers(ctx context.Context) []Found {
	var out []Found
	for _, engine := range []string{"docker", "podman"} {
		text, err := listContainers(ctx, engine)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 4 {
				continue
			}
			prefix, ok := containerPrefix(strings.ToLower(f[1] + " " + f[2]))
			if !ok {
				continue
			}
			cmd := strings.Fields(strings.Trim(f[2], `"`))
			argv := cmd
			if len(cmd) == 0 || !isEngineBin(filepath.Base(cmd[0])) {
				argv = append(prefix, cmd...)
			}
			a, ok := parseServe(argv)
			if !ok {
				continue
			}
			port := a.port
			matches := publishRE.FindAllStringSubmatch(f[3], -1)
			matched := false
			for _, m := range matches {
				if m[2] == strconv.Itoa(a.port) {
					port, _ = strconv.Atoi(m[1])
					matched = true
					break
				}
			}
			if !matched && len(matches) > 0 {
				if p, err := strconv.Atoi(matches[0][1]); err == nil && p > 0 && p < 65536 {
					port = p
				}
			}
			out = append(out, Found{Port: port, Model: a.model, Engine: a.engine, Source: engine, Container: f[0]})
		}
	}
	return out
}

// Discover finds the inference servers of this host: the processes under
// <root>/proc, the containers of docker and podman, and any OpenAI-compatible
// server answering on a listening loopback port (spec §8.5). It only reads:
// it starts, stops and records nothing.
func Discover(ctx context.Context, root string) ([]Found, error) {
	byPort := map[int]Found{}
	for _, f := range append(scanProcesses(root), scanContainers(ctx)...) {
		// A container's server also shows as a process: the container
		// entry, which knows the published port, wins.
		if prev, ok := byPort[f.Port]; ok && prev.Container != "" {
			continue
		}
		byPort[f.Port] = f
	}
	runs, _ := List(ctx)
	out := make([]Found, 0, len(byPort))
	for _, f := range byPort {
		f.URL = "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(f.Port))
		out = append(out, f)
	}
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(f *Found) {
			defer wg.Done()
			probeCandidate(ctx, f)
		}(&out[i])
	}
	wg.Wait()

	// Also probe listening loopback ports not already matched by process or
	// container scan, so servers in other namespaces or custom launchers show up.
	var extraPorts []int
	for _, p := range DetectPorts(root) {
		if _, exists := byPort[p]; !exists {
			extraPorts = append(extraPorts, p)
		}
	}
	for _, f := range detectPortsOn(ctx, extraPorts) {
		out = append(out, f)
	}

	for i := range out {
		for _, r := range runs {
			if r.State != StateExited && r.Port == out[i].Port && (r.Host == "" || isLocal(r.Host)) {
				out[i].Run = r.Name
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}

func isLocal(h string) bool {
	switch h {
	case "127.0.0.1", "localhost", "::1", "0.0.0.0", "::", "[::]":
		return true
	}
	return false
}
