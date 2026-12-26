package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/opengfx1030/bernie/internal/machine/gpu"
	"github.com/opengfx1030/bernie/internal/serving/runner"
	"github.com/opengfx1030/bernie/internal/serving/vllm"
	"github.com/opengfx1030/bernie/internal/support/hostroot"
)

// root is the host filesystem root the probes read.
var root = hostroot.Root()

const (
	// slowEvery is a multiple of historyStep (2 s) so slow samples land on ring points.
	slowEvery       = 4 * time.Second
	discoverEvery   = 10 * time.Second
	discoverTimeout = 2 * time.Second
)

// document is one event of GET /api/telemetry.
type document struct {
	Time          int64        `json:"time"` // Unix milliseconds
	GPUs          []gpu.Sample `json:"gpus"`
	Runs          []runMetrics `json:"runs"`
	SlowAgeS      float64      `json:"slow_age_s"`
	SlowIntervalS float64      `json:"slow_interval_s"`
}

// runMetrics is the live inference server state of one recorded or discovered run.
type runMetrics struct {
	Name       string       `json:"name"`
	URL        string       `json:"url"`
	State      string       `json:"state"`
	Engine     string       `json:"engine,omitempty"`
	Model      string       `json:"model,omitempty"`
	Source     string       `json:"source,omitempty"`
	Container  string       `json:"container,omitempty"`
	PID        int          `json:"pid,omitempty"`
	Discovered bool         `json:"discovered,omitempty"`
	Stats      *vllm.Stats  `json:"stats,omitempty"`
	Window     *vllm.Window `json:"window,omitempty"`
	GenTokS    float64      `json:"gen_tok_s"`
	PromptTokS float64      `json:"prompt_tok_s"`
	Error      string       `json:"error,omitempty"`
}

type target struct {
	row        runMetrics
	hasMetrics bool
}

type counters struct {
	at          time.Time
	gen, prompt float64
}

// Sampler holds state that lives as long as one hub sampler goroutine.
type Sampler struct {
	mu         sync.Mutex
	gpus       []gpu.GPU
	gpuT       time.Time
	prev       map[string]counters
	watchers   map[string]*runWatcher
	history    *History
	slow       []gpu.Sample
	slowAt     time.Time
	discovered []runner.Found
	discoverAt time.Time
	now        func() time.Time
	readFast   func(root string, gpus []gpu.GPU) []gpu.Sample
	readSlow   func(root string, gpus []gpu.GPU) []gpu.Sample
	discoverFn func(context.Context, string) ([]runner.Found, error)
	listRunsFn func(context.Context) ([]runner.Status, error)
}

func (s *Sampler) listRuns(ctx context.Context) ([]runner.Status, error) {
	if s.listRunsFn != nil {
		return s.listRunsFn(ctx)
	}
	return runner.List(ctx)
}

func (s *Sampler) discover(ctx context.Context) ([]runner.Found, error) {
	ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()
	if s.discoverFn != nil {
		return s.discoverFn(ctx, root)
	}
	return runner.Discover(ctx, root)
}

func (s *Sampler) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Sampler) fast(gpus []gpu.GPU) []gpu.Sample {
	if s.readFast != nil {
		return s.readFast(root, gpus)
	}
	return gpu.TelemetryFast(root, gpus)
}

func (s *Sampler) slowPass(gpus []gpu.GPU) []gpu.Sample {
	if s.readSlow != nil {
		return s.readSlow(root, gpus)
	}
	return gpu.TelemetrySlow(root, gpus)
}

// SetHistory gives the sampler the ring buffer it fills. The hub owns it.
func (s *Sampler) SetHistory(h *History) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = h
}

// Sample builds one telemetry document from a single hub goroutine.
func (s *Sampler) Sample(ctx context.Context) []byte {
	sp := s
	sp.mu.Lock()
	defer sp.mu.Unlock()
	now := sp.clock()
	if sp.gpus == nil || now.Sub(sp.gpuT) > 30*time.Second {
		g, _ := listGPUs()
		sp.gpus, sp.gpuT = g, now
	}
	cards := sp.fast(sp.gpus)
	slowFresh := false
	if sp.slow == nil || now.Sub(sp.slowAt) >= slowEvery {
		sp.slow = sp.slowPass(sp.gpus)
		sp.slowAt = now
		slowFresh = true
	}
	for i := range cards {
		if i < len(sp.slow) {
			gpu.MergeSlow(&cards[i], &sp.slow[i])
		}
	}
	t := document{
		Time:          now.UnixMilli(),
		GPUs:          cards,
		Runs:          []runMetrics{},
		SlowAgeS:      now.Sub(sp.slowAt).Seconds(),
		SlowIntervalS: slowEvery.Seconds(),
	}
	if t.GPUs == nil {
		t.GPUs = []gpu.Sample{}
	}

	if sp.discoverAt.IsZero() || now.Sub(sp.discoverAt) >= discoverEvery {
		found, err := sp.discover(ctx)
		sp.discoverAt = now
		if err == nil {
			sp.discovered = found
		}
	}
	runs, _ := sp.listRuns(ctx)
	targets := mergeTargets(runs, sp.discovered)
	t.Runs = make([]runMetrics, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		w := sp.watcher(tgt.row.Name, tgt.row.URL)
		wg.Add(1)
		go func(i int, tgt target, w *vllm.Watcher) {
			defer wg.Done()
			t.Runs[i] = scrapeTarget(ctx, tgt, w)
		}(i, tgt, w)
	}
	wg.Wait()

	sp.updateRatesAndPrune(now, t.Runs)
	if sp.history != nil {
		fleet, fleetPrompt, runSamples := summarizeRuns(t.Runs)
		sp.history.AddWithRuns(now, t.GPUs, fleet, fleetPrompt, slowFresh, runSamples)
	}
	b, err := json.Marshal(t)
	if err != nil {
		return []byte(`{"error":` + strconv.Quote(err.Error()) + `}`)
	}
	return b
}

func (sp *Sampler) updateRatesAndPrune(now time.Time, runs []runMetrics) {
	seen := make(map[string]bool, len(runs))
	if sp.prev == nil {
		sp.prev = map[string]counters{}
	}
	for i := range runs {
		m := &runs[i]
		seen[m.Name] = true
		if m.Stats == nil {
			continue
		}
		cur := counters{at: now, gen: m.Stats.GenerationTokens, prompt: m.Stats.PromptTokens}
		if p, ok := sp.prev[m.Name]; ok && now.Sub(p.at) < 5*time.Second {
			m.GenTokS = rate(p.gen, cur.gen, now.Sub(p.at))
			m.PromptTokS = rate(p.prompt, cur.prompt, now.Sub(p.at))
		}
		if m.GenTokS == 0 && m.Stats.LiveDecodeTokS != nil && (sp.prev[m.Name].at.IsZero() || m.Stats.RequestsRunning > 0) {
			m.GenTokS = *m.Stats.LiveDecodeTokS
		}
		if m.PromptTokS == 0 && m.Stats.LivePrefillTokS != nil && (sp.prev[m.Name].at.IsZero() || m.Stats.RequestsRunning > 0) {
			m.PromptTokS = *m.Stats.LivePrefillTokS
		}
		if m.Engine == "" && m.Stats.Engine != "" {
			m.Engine = m.Stats.Engine
		}
		sp.prev[m.Name] = cur
	}
	for name := range sp.prev {
		if !seen[name] {
			delete(sp.prev, name)
		}
	}
	for name := range sp.watchers {
		if !seen[name] {
			delete(sp.watchers, name)
		}
	}
}

func summarizeRuns(runs []runMetrics) (fleet, fleetPrompt float64, out []RunSample) {
	out = make([]RunSample, 0, len(runs))
	for i := range runs {
		m := &runs[i]
		fleet += m.GenTokS
		fleetPrompt += m.PromptTokS
		rs := RunSample{Name: m.Name, Engine: m.Engine, Model: m.Model, Source: m.Source, Discovered: m.Discovered}
		if m.Stats != nil {
			rs.HasStats = true
			rs.GenTokS, rs.PromptTokS = m.GenTokS, m.PromptTokS
			rs.RequestsRunning, rs.RequestsWaiting = m.Stats.RequestsRunning, m.Stats.RequestsWaiting
			rs.KVCacheUsage = m.Stats.KVCacheUsage
		}
		out = append(out, rs)
	}
	return fleet, fleetPrompt, out
}

func listGPUs() ([]gpu.GPU, error) {
	vis, err := gpu.Visible(root)
	if gpu.Restricted(err) {
		return []gpu.GPU{}, err
	}
	if errors.Is(err, fs.ErrNotExist) {
		return []gpu.GPU{}, nil
	}
	if vis.GPUs == nil {
		return []gpu.GPU{}, err
	}
	return vis.GPUs, err
}

func rate(prev, cur float64, dt time.Duration) float64 {
	if dt <= 0 || cur < prev {
		return 0
	}
	return (cur - prev) / dt.Seconds()
}

func scrape(ctx context.Context, r runner.Status, w *vllm.Watcher) runMetrics {
	row := runMetrics{Name: r.Name, URL: r.URL(), State: r.State, Engine: r.ServerEngine, Model: r.Model, Container: r.Container, PID: r.PID}
	return scrapeTarget(ctx, target{row: row, hasMetrics: true}, w)
}

func scrapeTarget(ctx context.Context, tgt target, w *vllm.Watcher) runMetrics {
	m := tgt.row
	ctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	reading, err := w.Sample(ctx)
	if err != nil {
		if m.State != runner.StateStarting && tgt.hasMetrics {
			m.Error = fmt.Sprint(err)
		}
		return m
	}
	m.Stats = &reading.Stats
	if reading.Window.Seconds > 0 {
		m.Window = &reading.Window
	}
	return m
}

func mergeTargets(runs []runner.Status, discovered []runner.Found) []target {
	out := make([]target, 0, len(runs)+len(discovered))
	usedNames, usedURLs, usedPorts := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for _, r := range runs {
		if r.State == runner.StateExited || r.Port <= 0 {
			continue
		}
		u := r.URL()
		usedNames[r.Name] = true
		usedURLs[strings.TrimRight(u, "/")] = true
		if r.Host == "" || isLocalHost(r.Host) {
			usedPorts[r.Port] = true
		}
		row := runMetrics{Name: r.Name, URL: u, State: r.State, Engine: r.ServerEngine, Model: r.Model, Container: r.Container, PID: r.PID}
		out = append(out, target{row: row, hasMetrics: true})
	}
	for _, f := range discovered {
		if !f.Healthy || f.URL == "" || f.Port <= 0 || f.Run != "" {
			continue
		}
		u := strings.TrimRight(f.URL, "/")
		if usedURLs[u] || usedPorts[f.Port] {
			continue
		}
		name := discoveredName(f, usedNames)
		usedNames[name], usedURLs[u], usedPorts[f.Port] = true, true, true
		row := runMetrics{Name: name, URL: f.URL, State: runner.StateRunning, Engine: f.Engine, Model: f.Model, Source: f.Source, Container: f.Container, PID: f.PID, Discovered: true}
		out = append(out, target{row: row, hasMetrics: f.Metrics})
	}
	return out
}

func isLocalHost(h string) bool {
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "0.0.0.0" || h == "::" || h == "[::]"
}

func discoveredName(f runner.Found, used map[string]bool) string {
	base := f.Container
	if base == "" {
		eng := strings.ReplaceAll(f.Engine, ".", "-")
		if eng == "" {
			eng = "server"
		}
		base = eng + "-" + strconv.Itoa(f.Port)
	}
	if base = sanitizeName(base); base == "" {
		base = "server-" + strconv.Itoa(f.Port)
	}
	suffix := "-" + strconv.Itoa(f.Port)
	name, stem := base, base
	if used[name] && !strings.HasSuffix(base, suffix) {
		name, stem = base+suffix, base+suffix
	}
	for i := 2; used[name]; i++ {
		name = stem + "-" + strconv.Itoa(i)
	}
	return name
}

func sanitizeName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(s))
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
			prevDash = r == '-'
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (sp *Sampler) watcher(name, url string) *vllm.Watcher {
	if sp.watchers == nil {
		sp.watchers = map[string]*runWatcher{}
	}
	rw, ok := sp.watchers[name]
	if !ok || rw.url != url {
		rw = &runWatcher{url: url, Watcher: vllm.NewWatcher(url, vllm.DefaultWindow)}
		sp.watchers[name] = rw
	}
	return rw.Watcher
}

type runWatcher struct {
	url string
	*vllm.Watcher
}
