package recipe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/opengfx1030/bernie/internal/support/paths"
)

// DefaultSyncURL is the primary opengfx1030/recipes bundle fetched by Sync.
// FallbackSyncURL is the GitHub archive used when DefaultSyncURL fails with
// a transport error or HTTP 5xx.
const (
	DefaultSyncURL  = "https://opengfx1030-recipes.kev29lt.workers.dev/v1/bundle.tar.gz"
	FallbackSyncURL = "https://github.com/opengfx1030/recipes/archive/refs/heads/main.tar.gz"
)

var (
	fallbackSyncURL = FallbackSyncURL
	syncTransport   http.RoundTripper
)

const (
	syncManifestName    = "sync.json"
	syncTimeout         = 30 * time.Second
	maxTarballBytes     = 32 << 20
	maxFileBytes        = 2 << 20
	maxExtractedBytes   = 64 << 20
	maxExtractedEntries = 2048
)

// SyncDir is the on-disk location of the synced opengfx1030/recipes catalog.
func SyncDir() string { return filepath.Join(paths.Data(), "recipes") }

// SyncStatus describes the state of the synced community recipe catalog.
type SyncStatus struct {
	Active        bool     `json:"active"`
	Source        string   `json:"source,omitempty"`
	DefaultSource string   `json:"default_source"`
	SyncedAt      string   `json:"synced_at,omitempty"`
	SHA256        string   `json:"sha256,omitempty"`
	ETag          string   `json:"etag,omitempty"`
	NotModified   bool     `json:"not_modified,omitempty"`
	RecipeCount   int      `json:"recipe_count"`
	Engines       []string `json:"engines,omitempty"`
	Errors        []string `json:"errors,omitempty"`
}

// ReadSyncStatus reads sync.json from SyncDir. Missing or invalid state is
// reported with Active=false.
func ReadSyncStatus() SyncStatus {
	st, dir := SyncStatus{DefaultSource: DefaultSyncURL}, SyncDir()
	b, err := os.ReadFile(filepath.Join(dir, syncManifestName))
	if err != nil {
		return st
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return SyncStatus{DefaultSource: DefaultSyncURL, Errors: []string{fmt.Sprintf("sync.json: %v", err)}}
	}
	st.DefaultSource = DefaultSyncURL
	st.Active = st.Active && st.RecipeCount > 0 && isDir(filepath.Join(dir, "recipes"))
	return st
}

func hasSyncedCatalog() bool { return ReadSyncStatus().Active }

// Sync fetches an opengfx1030/recipes catalog from an HTTP(S) .tar.gz URL, a
// local .tar.gz file, or a local directory containing recipes/. It validates
// that at least one recipe loads cleanly before atomically replacing SyncDir().
func Sync(ctx context.Context, source string) (SyncStatus, error) {
	if source == "" {
		source = os.Getenv("BERNIE_RECIPES_URL")
	}
	if source == "" {
		source = DefaultSyncURL
	}
	if ctx == nil {
		ctx = context.Background()
	}
	target := SyncDir()
	prev := ReadSyncStatus()
	parent := filepath.Dir(target)
	if _, err := paths.Ensure(parent); err != nil {
		return SyncStatus{}, err
	}
	stage, err := os.MkdirTemp(parent, "recipes-sync-*")
	if err != nil {
		return SyncStatus{}, err
	}
	defer os.RemoveAll(stage)
	if err := os.Chmod(stage, 0o755); err != nil {
		return SyncStatus{}, err
	}
	res, err := populateStage(ctx, source, stage, prev)
	if err != nil {
		return SyncStatus{}, err
	}
	if res.notModified {
		prev.DefaultSource = DefaultSyncURL
		prev.Source = res.source
		prev.SyncedAt = time.Now().UTC().Format(time.RFC3339)
		prev.NotModified = true
		if res.etag != "" {
			prev.ETag = res.etag
		}
		if err := writeSyncManifest(target, prev); err != nil {
			return SyncStatus{}, err
		}
		return prev, nil
	}
	if !isDir(filepath.Join(stage, "recipes")) {
		return SyncStatus{}, fmt.Errorf("sync source %q contains no recipes/ directory", res.source)
	}
	set := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	set.loadCommunityDir(stage)
	ids := set.IDs(false)
	if len(ids) == 0 {
		if len(set.Errors) > 0 {
			return SyncStatus{}, fmt.Errorf("sync source %q yielded 0 valid recipes (%s: %s)", res.source, set.Errors[0].Source, set.Errors[0].Err)
		}
		return SyncStatus{}, fmt.Errorf("sync source %q yielded 0 recipes", res.source)
	}
	engines := map[string]bool{}
	for _, id := range ids {
		if r := set.Recipes[id]; r != nil && r.Engine != "" {
			engines[r.Engine] = true
		}
	}
	var errMsgs []string
	stagePrefix := filepath.Clean(stage) + string(filepath.Separator)
	for _, e := range set.Errors {
		src := strings.TrimPrefix(e.Source, stagePrefix)
		errMsgs = append(errMsgs, fmt.Sprintf("%s: %s", src, e.Err))
	}
	st := SyncStatus{
		Active: true, Source: res.source, DefaultSource: DefaultSyncURL,
		SyncedAt: time.Now().UTC().Format(time.RFC3339), SHA256: res.sum,
		ETag: res.etag, NotModified: false,
		RecipeCount: len(ids), Engines: sortedKeys(engines), Errors: errMsgs,
	}
	if err := writeSyncManifest(stage, st); err != nil {
		return SyncStatus{}, err
	}
	return st, swapDir(stage, target)
}

type stageResult struct {
	source      string
	sum         string
	etag        string
	notModified bool
}

func writeSyncManifest(dir string, st SyncStatus) error {
	mb, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, syncManifestName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, append(mb, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func populateStage(ctx context.Context, source, stage string, prev SyncStatus) (stageResult, error) {
	if isHTTPURL(source) {
		res, data, retryFallback, err := fetchSyncHTTP(ctx, source, prev)
		if err != nil && retryFallback && source == DefaultSyncURL && fallbackSyncURL != "" && fallbackSyncURL != source {
			res, data, _, err = fetchSyncHTTP(ctx, fallbackSyncURL, prev)
		}
		if err != nil {
			return stageResult{}, err
		}
		if res.notModified {
			return res, nil
		}
		h := sha256.Sum256(data)
		res.sum = hex.EncodeToString(h[:])
		return res, extractTarGz(bytes.NewReader(data), stage)
	}
	info, err := os.Stat(source)
	if err != nil {
		return stageResult{}, err
	}
	if info.IsDir() {
		sum, err := copyCommunityDir(source, stage)
		return stageResult{source: source, sum: sum}, err
	}
	data, err := readLimitedFile(source, maxTarballBytes)
	if err != nil {
		return stageResult{}, err
	}
	h := sha256.Sum256(data)
	return stageResult{source: source, sum: hex.EncodeToString(h[:])}, extractTarGz(bytes.NewReader(data), stage)
}

func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func fetchSyncHTTP(ctx context.Context, url string, prev SyncStatus) (stageResult, []byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return stageResult{}, nil, false, err
	}
	if prev.Active && prev.Source == url && prev.ETag != "" {
		req.Header.Set("If-None-Match", prev.ETag)
	}
	client := &http.Client{Timeout: syncTimeout, Transport: syncTransport}
	resp, err := client.Do(req)
	if err != nil {
		return stageResult{}, nil, true, err
	}
	defer resp.Body.Close()
	etag := resp.Header.Get("ETag")
	if resp.StatusCode == http.StatusNotModified {
		if !prev.Active {
			return stageResult{}, nil, false, fmt.Errorf("fetch %s: unexpected HTTP 304 without an active local catalog", url)
		}
		return stageResult{source: url, etag: etag, notModified: true}, nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return stageResult{}, nil, resp.StatusCode >= 500, fmt.Errorf("fetch %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxTarballBytes, "fetch "+url+": archive")
	if err != nil {
		// Never fall back to GitHub when the primary returned HTTP 200 with an oversized archive.
		retry := !strings.Contains(err.Error(), "exceeds")
		return stageResult{}, nil, retry, err
	}
	return stageResult{source: url, etag: etag}, data, false, nil
}

func readLimited(r io.Reader, limit int64, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", label, limit)
	}
	return data, err
}

func readLimitedFile(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, limit, p)
}
