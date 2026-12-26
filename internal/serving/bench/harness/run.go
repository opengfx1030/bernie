package harness

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/opengfx1030/bernie/internal/support/paths"
)

// Run statuses stored in run.json.
const (
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// ErrRunNotFound means no stored harness run matches the requested id.
var ErrRunNotFound = errors.New("no stored harness run with that id")

// ErrRunActive means a delete was attempted on a run that is still running.
var ErrRunActive = errors.New("cannot delete a running harness run")

// RunOptions configures one harness launch.
type RunOptions struct {
	Tool      string
	URL       string
	Model     string
	Engine    string
	Tag       string
	Quick     bool
	ExtraArgs []string
	OnLine    func(string)
	OnStart   func(*RunRecord)
}

// RunRecord is <state>/bench/runs/<id>/run.json.
type RunRecord struct {
	ID         string    `json:"id"`
	Tool       string    `json:"tool"`
	ToolName   string    `json:"tool_name,omitempty"`
	Kind       string    `json:"kind,omitempty"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	DurationS  float64   `json:"duration_s,omitempty"`
	URL        string    `json:"url"`
	Model      string    `json:"model,omitempty"`
	Engine     string    `json:"engine,omitempty"`
	Tag        string    `json:"tag,omitempty"`
	Command    []string  `json:"command"`
	ExitCode   int       `json:"exit_code,omitempty"`
	Error      string    `json:"error,omitempty"`
	LogFile    string    `json:"log_file,omitempty"`
	ResultFile string    `json:"result_file,omitempty"`
	Summary    *Summary  `json:"summary,omitempty"`
}

// RunsDir returns <state>/bench/runs.
func RunsDir() string { return filepath.Join(paths.State(), "bench", "runs") }

func runDir(id string) string { return filepath.Join(RunsDir(), id) }

func newRunID(tool string, now time.Time) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(tool))
	if safe == "" {
		safe = "run"
	}
	return safe + "-" + now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:])
}

func safeRunID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}

// BuildCommand expands placeholders in the tool's resolved command template.
func BuildCommand(t Tool, o RunOptions, outFile string) ([]string, error) {
	tmpl := t.ResolvedCmd
	if len(tmpl) == 0 {
		tmpl = t.Command
	}
	if len(tmpl) == 0 {
		return nil, fmt.Errorf("harness %q has no command", t.ID)
	}
	rep := strings.NewReplacer(
		"{url}", o.URL,
		"{model}", o.Model,
		"{out}", outFile,
		"{tag}", o.Tag,
	)
	out := make([]string, 0, len(tmpl)+len(t.QuickArgs)+len(o.ExtraArgs))
	for _, arg := range tmpl {
		out = append(out, rep.Replace(arg))
	}
	if o.Quick {
		for _, arg := range t.QuickArgs {
			out = append(out, rep.Replace(arg))
		}
	}
	out = append(out, o.ExtraArgs...)
	return out, nil
}

func saveRecord(r *RunRecord) error {
	dir, err := paths.Ensure(runDir(r.ID))
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "run.json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Run executes tool t, streams output to output.log, parses result.json when
// available, and persists run.json under <state>/bench/runs/<id>/.
func Run(ctx context.Context, t Tool, o RunOptions) (*RunRecord, error) {
	now := time.Now().UTC()
	id := newRunID(t.ID, now)
	dir, err := paths.Ensure(runDir(id))
	if err != nil {
		return nil, err
	}
	resultFile := filepath.Join(dir, "result.json")
	logFile := filepath.Join(dir, "output.log")
	argv, err := BuildCommand(t, o, resultFile)
	if err != nil {
		return nil, err
	}
	rec := &RunRecord{
		ID: id, Tool: t.ID, ToolName: t.Name, Kind: t.Kind,
		Status: StatusRunning, StartedAt: now,
		URL: o.URL, Model: o.Model, Engine: o.Engine, Tag: o.Tag,
		Command: argv, LogFile: logFile,
	}
	if err := saveRecord(rec); err != nil {
		return nil, err
	}
	if o.OnStart != nil {
		cp := *rec
		o.OnStart(&cp)
	}

	lf, err := os.Create(logFile)
	if err != nil {
		rec.Status, rec.Error, rec.FinishedAt = StatusFailed, err.Error(), time.Now().UTC()
		_ = saveRecord(rec)
		return rec, err
	}
	defer lf.Close()

	outMode := t.ResolvedOut
	if outMode == "" {
		outMode = t.OutputMode
	}
	if outMode == "" {
		outMode = "file"
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		rec.Status, rec.Error, rec.FinishedAt = StatusFailed, err.Error(), time.Now().UTC()
		_ = saveRecord(rec)
		return rec, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		rec.Status, rec.Error, rec.FinishedAt = StatusFailed, err.Error(), time.Now().UTC()
		_ = saveRecord(rec)
		return rec, err
	}
	if err := cmd.Start(); err != nil {
		rec.Status, rec.Error, rec.FinishedAt = StatusFailed, err.Error(), time.Now().UTC()
		_ = saveRecord(rec)
		return rec, err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		case <-done:
		}
	}()

	var logMu sync.Mutex
	var outBuf bytes.Buffer
	var wg sync.WaitGroup
	drain := func(r io.Reader, capture bool) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), 2<<20)
		for sc.Scan() {
			line := sc.Text()
			logMu.Lock()
			_, _ = fmt.Fprintln(lf, line)
			if capture {
				outBuf.WriteString(line)
				outBuf.WriteByte('\n')
			}
			logMu.Unlock()
			if o.OnLine != nil {
				o.OnLine(line)
			}
		}
	}
	wg.Add(2)
	go drain(stdout, outMode == "stdout")
	go drain(stderr, false)
	wg.Wait()
	waitErr := cmd.Wait()
	close(done)

	rec.FinishedAt = time.Now().UTC()
	rec.DurationS = rec.FinishedAt.Sub(rec.StartedAt).Seconds()
	switch {
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(ctx.Err(), context.DeadlineExceeded):
		rec.Status = StatusCancelled
		rec.Error = ctx.Err().Error()
	case waitErr != nil:
		rec.Status = StatusFailed
		rec.Error = waitErr.Error()
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			rec.ExitCode = ee.ExitCode()
		}
	default:
		rec.Status = StatusDone
	}

	if outMode == "stdout" && outBuf.Len() > 0 && json.Valid(outBuf.Bytes()) {
		if err := os.WriteFile(resultFile, outBuf.Bytes(), 0o644); err == nil {
			rec.ResultFile = resultFile
			rec.Summary = ParseResult(t.Parser, outBuf.Bytes())
		}
	} else if data, err := os.ReadFile(resultFile); err == nil && len(data) > 0 {
		rec.ResultFile = resultFile
		rec.Summary = ParseResult(t.Parser, data)
	}
	_ = saveRecord(rec)
	if rec.Status == StatusDone {
		return rec, nil
	}
	if rec.Status == StatusCancelled {
		return rec, ctx.Err()
	}
	return rec, waitErr
}

// ListRuns returns stored harness runs, newest first.
func ListRuns() ([]RunRecord, error) {
	entries, err := os.ReadDir(RunsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RunRecord{}, nil
		}
		return nil, err
	}
	out := make([]RunRecord, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(RunsDir(), e.Name(), "run.json"))
		if err != nil {
			continue
		}
		var r RunRecord
		if json.Unmarshal(data, &r) == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func resolveRunID(id string) (string, error) {
	if !safeRunID(id) {
		return "", fmt.Errorf("invalid run id %q", id)
	}
	if _, err := os.Stat(filepath.Join(runDir(id), "run.json")); err == nil {
		return id, nil
	}
	runs, _ := ListRuns()
	var matches []string
	for _, r := range runs {
		if strings.HasPrefix(r.ID, id) {
			matches = append(matches, r.ID)
		}
	}
	switch len(matches) {
	case 0:
		return "", ErrRunNotFound
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("run id prefix %q matches %d runs", id, len(matches))
	}
}

// GetRun returns a stored harness run by exact id or unique prefix.
func GetRun(id string) (*RunRecord, error) {
	realID, err := resolveRunID(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(runDir(realID), "run.json"))
	if err != nil {
		return nil, err
	}
	var r RunRecord
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Logs returns up to the last tail lines of a run's output.log.
func Logs(id string, tail int) ([]string, bool, error) {
	r, err := GetRun(id)
	if err != nil {
		return nil, false, err
	}
	if r.LogFile == "" {
		return []string{}, false, nil
	}
	data, err := os.ReadFile(r.LogFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, false, nil
		}
		return nil, false, err
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return []string{}, false, nil
	}
	lines := strings.Split(text, "\n")
	truncated := false
	if tail > 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
		truncated = true
	}
	return lines, truncated, nil
}

// Delete removes a finished harness run directory.
func Delete(id string) (string, error) {
	realID, err := resolveRunID(id)
	if err != nil {
		return "", err
	}
	r, err := GetRun(realID)
	if err != nil {
		return "", err
	}
	if r.Status == StatusRunning {
		return "", ErrRunActive
	}
	if err := os.RemoveAll(runDir(realID)); err != nil {
		return "", err
	}
	return realID, nil
}
