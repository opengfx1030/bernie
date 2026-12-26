package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/opengfx1030/bernie/internal/serving/bench"
	"github.com/opengfx1030/bernie/internal/serving/bench/harness"
	"github.com/opengfx1030/bernie/internal/serving/runner"
	"github.com/opengfx1030/bernie/internal/serving/vllm"
)

// HarnessTools lists built-in and user-configured benchmark harnesses with
// availability resolved against this host.
func HarnessTools(ctx context.Context) []harness.Tool {
	return harness.ListTools(ctx)
}

// HarnessRuns returns stored external harness runs, newest first.
func HarnessRuns() ([]harness.RunRecord, error) {
	return harness.ListRuns()
}

// HarnessGet returns one stored harness run and up to tail lines of its log.
func HarnessGet(id string, tail int) (*harness.RunRecord, []string, bool, error) {
	rec, err := harness.GetRun(id)
	if err != nil {
		return nil, nil, false, err
	}
	lines, trunc, _ := harness.Logs(rec.ID, tail)
	return rec, lines, trunc, nil
}

// HarnessDelete removes a finished harness run.
func HarnessDelete(id string) (string, error) {
	return harness.Delete(id)
}

// HarnessCompare compares two stored benchmark harness runs.
func HarnessCompare(aID, bID string) (*harness.Comparison, error) {
	a, err := harness.GetRun(aID)
	if err != nil {
		return nil, err
	}
	b, err := harness.GetRun(bID)
	if err != nil {
		return nil, err
	}
	if a.ID == b.ID {
		return nil, fmt.Errorf("cannot compare run %q with itself", a.ID)
	}
	return harness.CompareRuns(a, b)
}

// ErrHarnessUnavailable means the requested tool is known but not installed.
type ErrHarnessUnavailable struct{ Tool harness.Tool }

func (e *ErrHarnessUnavailable) Error() string {
	msg := fmt.Sprintf("benchmark harness %q is not installed on this host", e.Tool.ID)
	if e.Tool.InstallHint != "" {
		msg += " (" + e.Tool.InstallHint + ")"
	}
	return msg
}

func prepareHarness(ctx context.Context, o harness.RunOptions) (harness.Tool, harness.RunOptions, error) {
	t, err := harness.GetTool(ctx, o.Tool)
	if err != nil {
		return t, o, err
	}
	if !t.Available {
		return t, o, &ErrHarnessUnavailable{Tool: t}
	}
	if o.URL == "" {
		o.URL = bench.DefaultURL()
	}
	o.URL = strings.TrimRight(o.URL, "/")
	if o.Model == "" {
		mctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if ids, err := vllm.New(o.URL).Models(mctx); err == nil && len(ids) > 0 {
			o.Model = ids[0]
		}
		cancel()
	}
	if o.Engine == "" {
		if runs, err := runner.List(ctx); err == nil {
			for _, r := range runs {
				if r.State != runner.StateExited && r.URL() == o.URL && r.ServerEngine != "" {
					o.Engine = r.ServerEngine
					break
				}
			}
		}
	}
	return t, o, nil
}

// HarnessRun runs an external benchmark harness synchronously, holding the
// shared benchmark lock so two runs never contend on the same GPU server.
func HarnessRun(ctx context.Context, o harness.RunOptions) (*harness.RunRecord, error) {
	if !benchMu.TryLock() {
		return nil, ErrBenchBusy
	}
	defer benchMu.Unlock()
	t, opts, err := prepareHarness(ctx, o)
	if err != nil {
		return nil, err
	}
	return harness.Run(ctx, t, opts)
}

var (
	harnessMu     sync.Mutex
	harnessCancel = map[string]context.CancelFunc{}
)

// HarnessStart launches a harness in the background and returns its initial
// running record. It holds benchMu until the subprocess finishes.
func HarnessStart(parent context.Context, o harness.RunOptions) (*harness.RunRecord, error) {
	if !benchMu.TryLock() {
		return nil, ErrBenchBusy
	}
	t, opts, err := prepareHarness(parent, o)
	if err != nil {
		benchMu.Unlock()
		return nil, err
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(parent))
	started := make(chan *harness.RunRecord, 1)
	opts.OnStart = func(rec *harness.RunRecord) {
		harnessMu.Lock()
		harnessCancel[rec.ID] = cancel
		harnessMu.Unlock()
		started <- rec
	}
	go func() {
		defer benchMu.Unlock()
		defer cancel()
		rec, _ := harness.Run(runCtx, t, opts)
		if rec != nil {
			harnessMu.Lock()
			delete(harnessCancel, rec.ID)
			harnessMu.Unlock()
		}
	}()
	select {
	case rec := <-started:
		return rec, nil
	case <-time.After(3 * time.Second):
		cancel()
		return nil, errors.New("harness failed to start")
	}
}

// HarnessCancel stops a background harness run started by HarnessStart.
func HarnessCancel(id string) (string, bool) {
	harnessMu.Lock()
	defer harnessMu.Unlock()
	for runID, fn := range harnessCancel {
		if runID == id || strings.HasPrefix(runID, id) {
			fn()
			return runID, true
		}
	}
	return "", false
}
