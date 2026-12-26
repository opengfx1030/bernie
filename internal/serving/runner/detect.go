package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

// probePorts are the loopback ports bernie always tries: vLLM/radiance,
// llama.cpp/hix2/tensorfold, strata and fork launcher defaults.
var probePorts = []int{8000, 8001, 8080, 8081, 8090, 8191, 18081, 18094, 18220}

// detectLimit bounds the ports taken from the LISTEN table of the host.
const detectLimit = 32

// detectTimeout is the deadline of one endpoint probe. A port that accepts a
// connection and never answers must not hold the scan.
const detectTimeout = 400 * time.Millisecond

// DetectPorts returns the loopback ports to probe: the known engine ports,
// then LISTEN ports reported by <root>/proc/net/tcp*.
func DetectPorts(root string) []int {
	if root == "" {
		root = hostroot.Root()
	}
	seen := map[int]bool{}
	var out []int
	add := func(p int) {
		if p > 0 && p < 65536 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range probePorts {
		add(p)
	}
	for _, name := range []string{"proc/net/tcp", "proc/net/tcp6"} {
		f, err := os.Open(filepath.Join(root, name))
		if err != nil {
			continue
		}
		for _, p := range ParseListen(f) {
			if len(out) >= detectLimit {
				break
			}
			add(p)
		}
		f.Close()
		if len(out) >= detectLimit {
			break
		}
	}
	return out
}

// ParseListen returns the local ports in LISTEN state of one /proc/net/tcp*
// table. The format is fixed; a line that does not parse is skipped.
func ParseListen(r io.Reader) []int {
	var out []int
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[0] == "sl" || f[3] != "0A" {
			continue
		}
		i := strings.LastIndexByte(f[1], ':')
		if i < 0 {
			continue
		}
		p, err := strconv.ParseInt(f[1][i+1:], 16, 32)
		if err == nil && p > 0 && p < 65536 {
			out = append(out, int(p))
		}
	}
	return out
}

// detectPortsOn probes unknown listening ports concurrently. A port is
// accepted only when both /health and /v1/models return 2xx with a model id.
func detectPortsOn(ctx context.Context, ports []int) []Found {
	if len(ports) == 0 {
		return nil
	}
	var mu sync.Mutex
	var found []Found
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, port := range ports {
		wg.Add(1)
		sem <- struct{}{}
		go func(p int) {
			defer wg.Done()
			defer func() { <-sem }()
			if f, ok := probeUnknownPort(ctx, p); ok {
				mu.Lock()
				found = append(found, f)
				mu.Unlock()
			}
		}(port)
	}
	wg.Wait()
	return found
}

// probeCandidate checks /health, /v1/models and optional /metrics on a server
// already found via process or container scan.
func probeCandidate(ctx context.Context, f *Found) {
	healthBody, err := getFast(ctx, f.URL+"/health")
	if err != nil {
		return
	}
	f.Healthy = true
	modelsBody, _ := getFast(ctx, f.URL+"/v1/models")
	if f.Model == "" && len(modelsBody) > 0 {
		f.Model = firstModel(modelsBody)
	}
	metricsBody, mErr := getFast(ctx, f.URL+"/metrics")
	if mErr == nil {
		f.Metrics = true
	}
	eng := fingerprintEngine(healthBody, metricsBody, nil)
	if eng == "" && looksLikeRadianceHealth(healthBody) {
		versionBody, _ := getFast(ctx, f.URL+"/version")
		eng = fingerprintEngine(healthBody, metricsBody, versionBody)
	}
	if eng != "" {
		f.Engine = eng
	} else if f.Engine == "" {
		f.Engine = "openai"
	}
}

// probeUnknownPort probes a port without a process/container match. Both
// /health and /v1/models (with at least one model) must answer to avoid
// false positives from unrelated local HTTP servers.
func probeUnknownPort(ctx context.Context, port int) (Found, bool) {
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	healthBody, err := getFast(ctx, base+"/health")
	if err != nil {
		return Found{}, false
	}
	modelsBody, err := getFast(ctx, base+"/v1/models")
	if err != nil {
		return Found{}, false
	}
	model := firstModel(modelsBody)
	if model == "" {
		return Found{}, false
	}
	metricsBody, mErr := getFast(ctx, base+"/metrics")
	eng := fingerprintEngine(healthBody, metricsBody, nil)
	if eng == "" && looksLikeRadianceHealth(healthBody) {
		versionBody, _ := getFast(ctx, base+"/version")
		eng = fingerprintEngine(healthBody, metricsBody, versionBody)
	}
	if eng == "" {
		eng = "openai"
	}
	return Found{
		URL:     base,
		Port:    port,
		Model:   model,
		Engine:  eng,
		Source:  "port",
		Healthy: true,
		Metrics: mErr == nil,
	}, true
}

func getFast(ctx context.Context, target string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, detectTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(target, "/metrics") {
		req.Header.Set("Accept", "text/plain; version=0.0.4, */*;q=0.1")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s: %s", target, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<10))
}

// fingerprintEngine identifies the inference engine from /metrics, /health
// and optional /version bodies. hix2, radiance, strata and tensorfold are
// checked before vllm because they can emit vllm:* compatibility metrics.
func fingerprintEngine(healthBody, metricsBody, versionBody []byte) string {
	if len(metricsBody) > 0 {
		text := string(metricsBody)
		switch {
		case strings.Contains(text, "hix2_"):
			return "hix2"
		case strings.Contains(text, "radiance:"):
			return "radiance"
		case strings.Contains(text, "strata:"):
			return "strata"
		case strings.Contains(text, "tensorfold:"):
			return "tensorfold"
		case strings.Contains(text, "llamacpp:"):
			return "llama.cpp"
		case strings.Contains(text, "vllm:"):
			return "vllm"
		}
	}
	if len(healthBody) > 0 {
		var h map[string]any
		if json.Unmarshal(healthBody, &h) == nil {
			if e, ok := h["engine"].(string); ok && e != "" {
				return e
			}
			if _, ok := h["zero_rocm"]; ok {
				return "hix2"
			}
			if _, ok1 := h["in_flight"]; ok1 {
				if _, ok2 := h["queue_cap"]; ok2 {
					return "radiance"
				}
			}
			if _, ok1 := h["live"]; ok1 {
				if _, ok2 := h["backend"]; ok2 {
					return "tensorfold"
				}
			}
		}
	}
	if len(versionBody) > 0 {
		var v struct {
			Engine string `json:"engine"`
		}
		if json.Unmarshal(versionBody, &v) == nil && v.Engine != "" {
			return v.Engine
		}
	}
	return ""
}

func looksLikeRadianceHealth(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	var h map[string]any
	if json.Unmarshal(body, &h) != nil {
		return false
	}
	_, ok1 := h["in_flight"]
	_, ok2 := h["queue_cap"]
	return ok1 && ok2
}

// discoverEngines is the scan behind ConnectDetected. Tests replace it.
var discoverEngines = func(ctx context.Context) ([]Found, error) {
	return Discover(ctx, hostroot.Root())
}

// ConnectDetected returns the serving run of this host. A live record is
// returned as it is. With no live record, the best healthy unattached engine
// discovered on this host is registered as a foreign run. A host with no
// running engine returns nil, "", nil.
func ConnectDetected(ctx context.Context, name string) (*Record, string, error) {
	if runs, err := List(ctx); err == nil {
		for _, st := range runs {
			if st.State != StateExited {
				return &st.Record, "", nil
			}
		}
	}
	found, err := discoverEngines(ctx)
	if err != nil {
		return nil, "", err
	}
	var candidates []Found
	for _, f := range found {
		if f.Healthy && f.Run == "" {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		return nil, "", nil
	}
	// Prefer known engines (hix2, radiance, strata, tensorfold, vllm, llama.cpp),
	// then probePorts order, then port ascending.
	portRank := map[int]int{}
	for i, p := range probePorts {
		portRank[p] = i + 1
	}
	rankPort := func(p int) int {
		if r := portRank[p]; r > 0 {
			return r
		}
		return len(probePorts) + 1
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		ki := candidates[i].Engine != "" && candidates[i].Engine != "openai"
		kj := candidates[j].Engine != "" && candidates[j].Engine != "openai"
		if ki != kj {
			return ki
		}
		ri, rj := rankPort(candidates[i].Port), rankPort(candidates[j].Port)
		if ri != rj {
			return ri < rj
		}
		return candidates[i].Port < candidates[j].Port
	})
	d := candidates[0]
	if name == "" {
		switch {
		case d.Container != "":
			name = d.Container
		case d.Engine != "" && d.Engine != "openai":
			name = strings.ReplaceAll(d.Engine, ".", "-")
		default:
			name = "attached"
		}
	}
	rec, err := Attach(ctx, AttachOptions{Name: name, URL: d.URL})
	if err != nil {
		rec, err = Attach(ctx, AttachOptions{Name: fmt.Sprintf("%s-%d", name, d.Port), URL: d.URL})
		if err != nil {
			return nil, "", err
		}
	}
	return rec, d.Model, nil
}
