package recipe

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/opengfx1030/bernie/internal/support/paths"
)

// DefaultSyncURL is the upstream opengfx1030/recipes archive fetched by Sync.
const DefaultSyncURL = "https://github.com/opengfx1030/recipes/archive/refs/heads/main.tar.gz"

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
	sum, err := populateStage(ctx, source, stage)
	if err != nil {
		return SyncStatus{}, err
	}
	if !isDir(filepath.Join(stage, "recipes")) {
		return SyncStatus{}, fmt.Errorf("sync source %q contains no recipes/ directory", source)
	}
	set := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	set.loadCommunityDir(stage)
	if len(set.Recipes) == 0 {
		if len(set.Errors) > 0 {
			return SyncStatus{}, fmt.Errorf("sync source %q yielded 0 valid recipes (%s: %s)", source, set.Errors[0].Source, set.Errors[0].Err)
		}
		return SyncStatus{}, fmt.Errorf("sync source %q yielded 0 recipes", source)
	}
	engines := map[string]bool{}
	for _, r := range set.Recipes {
		if r.Engine != "" {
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
		Active: true, Source: source, DefaultSource: DefaultSyncURL,
		SyncedAt: time.Now().UTC().Format(time.RFC3339), SHA256: sum,
		RecipeCount: len(set.Recipes), Engines: sortedKeys(engines), Errors: errMsgs,
	}
	mb, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return SyncStatus{}, err
	}
	if err := os.WriteFile(filepath.Join(stage, syncManifestName), append(mb, '\n'), 0o644); err != nil {
		return SyncStatus{}, err
	}
	return st, swapDir(stage, target)
}

func populateStage(ctx context.Context, source, stage string) (string, error) {
	var data []byte
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return "", err
		}
		resp, err := (&http.Client{Timeout: syncTimeout}).Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("fetch %s: HTTP %d", source, resp.StatusCode)
		}
		data, err = readLimited(resp.Body, maxTarballBytes, "fetch "+source+": archive")
		if err != nil {
			return "", err
		}
	} else if info, err := os.Stat(source); err != nil {
		return "", err
	} else if info.IsDir() {
		return copyCommunityDir(source, stage)
	} else {
		var err error
		if data, err = readLimitedFile(source, maxTarballBytes); err != nil {
			return "", err
		}
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), extractTarGz(bytes.NewReader(data), stage)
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

func writeRelFile(dst, rel string, data []byte) error {
	out := filepath.Join(dst, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

func extractTarGz(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	tr, stripPrefix, prefixSet := tar.NewReader(gz), "", false
	var totalBytes int64
	var entries int
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		entries++
		if entries > maxExtractedEntries {
			return fmt.Errorf("tar archive exceeds %d entries", maxExtractedEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("tar entry %q: symlinks and hard links are not allowed", hdr.Name)
		}
		raw := strings.ReplaceAll(hdr.Name, "\\", "/")
		if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
			return fmt.Errorf("tar entry %q: absolute paths are not allowed", hdr.Name)
		}
		for _, seg := range strings.Split(raw, "/") {
			if seg == ".." {
				return fmt.Errorf("tar entry %q: path traversal is not allowed", hdr.Name)
			}
		}
		clean := path.Clean(strings.TrimPrefix(raw, "./"))
		if clean == "." {
			continue
		}
		if !prefixSet {
			prefixSet = true
			if first, _, hasSlash := strings.Cut(clean, "/"); first != "recipes" && first != "engines.lock" && (hasSlash || hdr.Typeflag == tar.TypeDir) {
				stripPrefix = first + "/"
			}
		}
		rel := clean
		if stripPrefix != "" {
			if clean+"/" == stripPrefix || !strings.HasPrefix(clean, stripPrefix) {
				continue
			}
			rel = strings.TrimPrefix(clean, stripPrefix)
		}
		if !isAllowedSyncPath(rel) {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(rel)), 0o755); err != nil {
				return err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("tar entry %q: non-regular files are not allowed", hdr.Name)
		}
		if hdr.Size > maxFileBytes {
			return fmt.Errorf("tar entry %q: file exceeds %d bytes", hdr.Name, maxFileBytes)
		}
		data, err := readLimited(tr, maxFileBytes, "tar entry "+hdr.Name)
		if err != nil {
			return err
		}
		totalBytes += int64(len(data))
		if totalBytes > maxExtractedBytes {
			return fmt.Errorf("tar archive exceeds %d bytes extracted", maxExtractedBytes)
		}
		if err := writeRelFile(dst, rel, data); err != nil {
			return err
		}
	}
}

func copyCommunityDir(src, dst string) (string, error) {
	recipesSrc := filepath.Join(src, "recipes")
	if !isDir(recipesSrc) {
		return "", fmt.Errorf("%s contains no recipes/ directory", src)
	}
	copied := map[string][]byte{}
	if fi, err := os.Lstat(filepath.Join(src, "engines.lock")); err == nil {
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("engines.lock must be a regular file")
		}
		if data, err := readLimitedFile(filepath.Join(src, "engines.lock"), maxFileBytes); err != nil {
			return "", err
		} else {
			copied["engines.lock"] = data
		}
	}
	if err := filepath.WalkDir(recipesSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return fmt.Errorf("%s: symlinks and non-regular files are not allowed", p)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		data, err := readLimitedFile(p, maxFileBytes)
		if err == nil {
			copied[filepath.ToSlash(rel)] = data
		}
		return err
	}); err != nil {
		return "", err
	}
	h := sha256.New()
	for _, rel := range sortedKeys(copied) {
		h.Write([]byte(rel + "\x00"))
		h.Write(copied[rel])
		h.Write([]byte{0})
		if err := writeRelFile(dst, rel, copied[rel]); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isAllowedSyncPath(rel string) bool {
	return rel == "engines.lock" || rel == "recipes" || strings.HasPrefix(rel, "recipes/")
}

func swapDir(stage, target string) error {
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return os.Rename(stage, target)
	}
	backup := target + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Rename(backup, target)
		return err
	}
	return os.RemoveAll(backup)
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
