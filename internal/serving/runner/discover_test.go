package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestParseServe(t *testing.T) {
	cases := []struct {
		cmd    string
		ok     bool
		port   int
		model  string
		engine string
	}{
		{"/opt/venv/bin/vllm serve Qwen/Qwen3-8B --port 8001", true, 8001, "Qwen/Qwen3-8B", "vllm"},
		{"vllm serve /models/q27 --served-model-name q27 --port=9000", true, 9000, "q27", "vllm"},
		{"python3 -m vllm.entrypoints.openai.api_server --model org/m --host 0.0.0.0", true, 8000, "org/m", "vllm"},
		{"python -m vllm.entrypoints.cli.main serve org/m --tensor-parallel-size 4", true, 8000, "org/m", "vllm"},
		{"/usr/local/bin/hix2 serve --model /m/qwen4 --port 18094", true, 18094, "/m/qwen4", "hix2"},
		{"/opt/radiance/bin/radiance --model /m/rad --port 8002", true, 8002, "/m/rad", "radiance"},
		{"radiance bench --model /m/rad", false, 0, "", ""},
		{"/usr/bin/llama-server -m /m/model.gguf --alias local -p 8081", true, 8081, "local", "llama.cpp"},
		{"vllm bench serve --port 8001", false, 0, "", ""},
		{"/usr/bin/python3 server.py --port 8000", false, 0, "", ""},
	}
	for _, c := range cases {
		a, ok := parseServe(strings.Fields(c.cmd))
		if ok != c.ok || (ok && (a.port != c.port || a.model != c.model || a.engine != c.engine)) {
			t.Errorf("%q: ok %v port %d model %q engine %q", c.cmd, ok, a.port, a.model, a.engine)
		}
	}
}

// writeProc writes a fake /proc/<pid>/cmdline.
func writeProc(t *testing.T, root string, pid int, argv ...string) {
	t.Helper()
	dir := filepath.Join(root, "proc", strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(strings.Join(argv, "\x00")+"\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverFindsProcessesAndContainers(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.Write([]byte("{}"))
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"org/live"}]}`))
		case "/metrics":
			w.Write([]byte("vllm:num_requests_running 0\n"))
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	live, _ := strconv.Atoi(u.Port())

	root := t.TempDir()
	writeProc(t, root, 100, "/venv/bin/vllm", "serve", "org/live", "--port", u.Port())
	writeProc(t, root, 101, "/venv/bin/vllm", "serve", "org/dead", "--port", "1")
	writeProc(t, root, 102, "bash", "-c", "sleep 10")
	old := listContainers
	t.Cleanup(func() { listContainers = old })
	listContainers = func(_ context.Context, engine string) (string, error) {
		if engine != "docker" {
			return "", nil
		}
		return "vllm-a\tvllm/vllm-openai:latest\t\"--model org/c --port 8000\"\t0.0.0.0:18555->8000/tcp\n" +
			"web\tnginx\t\"nginx -g daemon off;\"\t0.0.0.0:80->80/tcp\n" +
			"rad-a\topengfx1030/radiance:latest\t\"--model org/r --port 8000\"\t0.0.0.0:18557->8000/tcp\n" +
			"vllm-host\trocm/vllm\t\"vllm serve org/h --port 18556\"\t\n", nil
	}
	found, err := Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]Found{}
	for _, f := range found {
		got[f.Port] = f
	}
	if len(found) < 5 {
		t.Fatalf("found %+v, want at least 5 servers", found)
	}
	if f := got[live]; f.Model != "org/live" || f.Source != "process" || f.PID != 100 || !f.Healthy || !f.Metrics || f.Engine != "vllm" {
		t.Errorf("the live process: %+v", f)
	}
	if f := got[1]; f.Healthy {
		t.Errorf("a server that does not answer is healthy: %+v", f)
	}
	if f := got[18555]; f.Container != "vllm-a" || f.Model != "org/c" || f.Source != "docker" || f.Engine != "vllm" {
		t.Errorf("the published container: %+v", f)
	}
	if f := got[18556]; f.Container != "vllm-host" || f.Model != "org/h" || f.Engine != "vllm" {
		t.Errorf("the host-network container: %+v", f)
	}
	if f := got[18557]; f.Container != "rad-a" || f.Model != "org/r" || f.Engine != "radiance" {
		t.Errorf("the radiance container: %+v", f)
	}

	// A server that bernie already records names its run.
	rec := &Record{Name: "mine", Host: "127.0.0.1", Port: live, Foreign: true}
	if err := writeRecord(rec); err != nil {
		t.Fatal(err)
	}
	found, _ = Discover(context.Background(), root)
	for _, f := range found {
		if f.Port == live && f.Run != "mine" {
			t.Errorf("the recorded server names run %q, want mine", f.Run)
		}
	}
}
