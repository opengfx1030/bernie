package recipe

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type tarEntry struct {
	name string
	body string
	mode byte
	link string
}

func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		mode := e.mode
		if mode == 0 {
			mode = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: mode,
			Mode:     0o644,
			Size:     int64(len(e.body)),
			Linkname: e.link,
		}
		if mode == tar.TypeDir {
			hdr.Mode = 0o755
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if mode == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sampleTarEntries(prefix string) []tarEntry {
	return []tarEntry{
		{name: prefix + "README.md", body: "ignored\n"},
		{name: prefix + "engines.lock", body: "vllm-rdna\thttps://example/v\tmain@abc\tghcr.io/example/vllm:1\n"},
		{name: prefix + "recipes/vllm-rdna/fam/Mod/demo.env", body: "# Demo\nSERVED_NAME=demo\nHOST=127.0.0.1\nPORT=18000\nTP=1\n"},
		{name: prefix + "recipes/vllm-rdna/fam/Mod/demo.yaml", body: "served-model-name: \"${SERVED_NAME}\"\nhost: \"${HOST}\"\nport: ${PORT}\ntensor-parallel-size: ${TP}\n"},
	}
}

func TestSyncHTTPAndLoadBehavior(t *testing.T) {
	dataDir := t.TempDir()
	cfgDir := t.TempDir()
	t.Setenv("BERNIE_DATA_DIR", dataDir)
	t.Setenv("BERNIE_CONFIG_DIR", cfgDir)
	t.Setenv("BERNIE_RECIPES", "")
	t.Setenv("BERNIE_BUILTIN_RECIPES", "")

	// Offline before sync: full built-ins load, status inactive.
	if st := ReadSyncStatus(); st.Active || st.DefaultSource != DefaultSyncURL {
		t.Fatalf("initial status = %+v", st)
	}
	offline := Load()
	if offline.Recipes["27b-awq"] == nil {
		t.Fatalf("offline Load missing built-in 27b-awq")
	}

	tarball := makeTarGz(t, sampleTarEntries("recipes-main/"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarball)
	}))
	defer srv.Close()

	st, err := Sync(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("Sync HTTP: %v", err)
	}
	if !st.Active || st.RecipeCount != 1 || st.SHA256 == "" || len(st.Engines) != 1 || st.Engines[0] != "vllm" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(SyncDir(), "README.md")); !os.IsNotExist(err) {
		t.Errorf("README.md should not be extracted into SyncDir")
	}
	if !ReadSyncStatus().Active {
		t.Errorf("ReadSyncStatus should report active after sync")
	}

	// Synced catalog active: only engines/*.yaml starters + synced recipes load.
	synced := Load()
	if synced.Recipes["demo"] == nil {
		t.Fatalf("synced Load missing demo recipe")
	}
	if synced.Recipes["hix2-serve"] == nil {
		t.Errorf("synced Load missing engines/* starter hix2-serve")
	}
	if synced.Recipes["27b-awq"] != nil {
		t.Errorf("synced Load should skip non-engine built-in 27b-awq")
	}

	// BERNIE_BUILTIN_RECIPES=1 restores full built-ins while keeping synced overlay.
	t.Setenv("BERNIE_BUILTIN_RECIPES", "1")
	both := Load()
	if both.Recipes["27b-awq"] == nil || both.Recipes["demo"] == nil {
		t.Errorf("BERNIE_BUILTIN_RECIPES=1 should load built-ins and synced recipes")
	}
}

func TestSyncLocalTarAndDir(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("BERNIE_DATA_DIR", dataDir)

	tarPath := filepath.Join(t.TempDir(), "recipes.tar.gz")
	if err := os.WriteFile(tarPath, makeTarGz(t, sampleTarEntries("")), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Sync(context.Background(), tarPath)
	if err != nil || st.RecipeCount != 1 {
		t.Fatalf("Sync local tar: st=%+v err=%v", st, err)
	}

	srcDir := t.TempDir()
	writeFile(t, filepath.Join(srcDir, "engines.lock"), "hix2\thttps://example/h\tmain@1\tghcr.io/example/hix2:1\n")
	writeFile(t, filepath.Join(srcDir, "README.md"), "ignore me\n")
	rdir := filepath.Join(srcDir, "recipes/hix2/fam/Mod")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(rdir, "h1.env"), "# Hix2\nHOST=127.0.0.1\nPORT=18001\nGPUS=0\n")
	writeFile(t, filepath.Join(rdir, "h1.args"), "serve\n--model\n${MODEL}\n--host\n${HOST}\n--port\n${PORT}\n--gpus\n${GPUS}\n")

	st1, err := Sync(context.Background(), srcDir)
	if err != nil {
		t.Fatalf("Sync dir: %v", err)
	}
	st2, err := Sync(context.Background(), srcDir)
	if err != nil {
		t.Fatalf("Sync dir repeat: %v", err)
	}
	if st1.SHA256 != st2.SHA256 || st1.SHA256 == "" {
		t.Errorf("dir SHA256 not deterministic: %q vs %q", st1.SHA256, st2.SHA256)
	}
}

func TestSyncRejectsUnsafeEntriesAndPreservesOld(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("BERNIE_DATA_DIR", dataDir)

	// Seed a valid synced catalog first.
	good := filepath.Join(t.TempDir(), "good.tar.gz")
	if err := os.WriteFile(good, makeTarGz(t, sampleTarEntries("recipes-main/")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(context.Background(), good); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		entries []tarEntry
		wantErr string
	}{
		{"traversal", []tarEntry{{name: "recipes-main/../evil.env", body: "X=1"}}, "path traversal is not allowed"},
		{"nested-traversal", []tarEntry{{name: "recipes-main/recipes/../recipes/foo.env", body: "X=1"}}, "path traversal is not allowed"},
		{"absolute", []tarEntry{{name: "/etc/passwd", body: "root"}}, "absolute"},
		{"symlink", []tarEntry{{name: "recipes-main/recipes/a/link.env", mode: tar.TypeSymlink, link: "/etc/passwd"}}, "symlink"},
		{"oversize", []tarEntry{{name: "recipes-main/recipes/a/big.env", body: strings.Repeat("a", maxFileBytes+1)}}, "exceeds"},
		{"empty", []tarEntry{{name: "recipes-main/README.md", body: "only readme"}}, "no recipes/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), tc.name+".tar.gz")
			if err := os.WriteFile(p, makeTarGz(t, tc.entries), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Sync(context.Background(), p); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
	// Previous valid sync must still be intact.
	if st := ReadSyncStatus(); !st.Active || st.RecipeCount != 1 {
		t.Fatalf("previous catalog damaged: %+v", st)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSyncNotModifiedFallbackAndV2Catalog(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("BERNIE_DATA_DIR", dataDir)
	t.Setenv("BERNIE_CONFIG_DIR", t.TempDir())
	t.Setenv("BERNIE_BUILTIN_RECIPES", "")

	v2Tar := makeTarGz(t, []tarEntry{
		{name: "bundle/profiles/_gfx1030-base.yaml", body: "schema: 2\nenv:\n  BASE_FLAG: \"1\"\n"},
		{name: "bundle/engines/vllm-rdna.yaml", body: "name: vllm-rdna\n"},
		{name: "bundle/recipes/vllm-rdna/demo/qwen.recipe.yaml", body: "schema: 2\nextends: [profiles/_gfx1030-base]\nname: Qwen\nstatus: experimental\nengine:\n  name: vllm-rdna\n  commit: abc\nmodel:\n  source: org/qwen\nhardware:\n  arch: [gfx1030]\n  gpus: 1\n"},
	})

	// 1) 304 Not Modified sends If-None-Match and keeps existing synced files.
	var gotINM string
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		gotINM = r.Header.Get("If-None-Match")
		if hits == 1 {
			w.Header().Set("ETag", `"v1-etag"`)
			_, _ = w.Write(v2Tar)
			return
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	st1, err := Sync(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if !st1.Active || st1.ETag != `"v1-etag"` || st1.NotModified || st1.RecipeCount != 1 {
		t.Fatalf("unexpected st1: %+v", st1)
	}
	st2, err := Sync(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("304 sync: %v", err)
	}
	if gotINM != `"v1-etag"` {
		t.Errorf("If-None-Match = %q, want %q", gotINM, `"v1-etag"`)
	}
	if !st2.NotModified || !st2.Active || st2.RecipeCount != 1 {
		t.Fatalf("unexpected st2: %+v", st2)
	}

	// Verify synced v2 profile + .recipe.yaml resolve properly.
	loaded := Load()
	r, err := loaded.Resolve("qwen")
	if err != nil {
		t.Fatalf("Resolve synced qwen: %v (errors=%+v)", err, loaded.Errors)
	}
	if r.Env["BASE_FLAG"] != "1" || r.Engine != "vllm" {
		t.Errorf("unexpected resolved synced recipe: env=%v engine=%q", r.Env, r.Engine)
	}

	// 2) DefaultSyncURL HTTP 502 falls back automatically to fallbackSyncURL.
	fbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"fb-etag"`)
		_, _ = w.Write(v2Tar)
	}))
	defer fbSrv.Close()

	origFB, origTR := fallbackSyncURL, syncTransport
	fallbackSyncURL = fbSrv.URL
	syncTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == DefaultSyncURL {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Body:       http.NoBody,
				Header:     http.Header{},
				Request:    req,
			}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})
	defer func() {
		fallbackSyncURL = origFB
		syncTransport = origTR
	}()

	stFB, err := Sync(context.Background(), DefaultSyncURL)
	if err != nil {
		t.Fatalf("fallback sync: %v", err)
	}
	if stFB.Source != fbSrv.URL || stFB.DefaultSource != DefaultSyncURL || stFB.ETag != `"fb-etag"` || stFB.RecipeCount != 1 {
		t.Fatalf("unexpected fallback status: %+v", stFB)
	}

	// 3) Oversized HTTP 200 on primary does NOT fall back to GitHub.
	fbHits := 0
	fbSrv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fbHits++
		_, _ = w.Write(v2Tar)
	}))
	defer fbSrv2.Close()
	fallbackSyncURL = fbSrv2.URL
	syncTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == DefaultSyncURL {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.MaxBytesReader(nil, ioNopCloser(strings.Repeat("x", maxTarballBytes+10)), maxTarballBytes+100),
				Header:     http.Header{},
				Request:    req,
			}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})
	if _, err := Sync(context.Background(), DefaultSyncURL); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected oversized error, got %v", err)
	}
	if fbHits != 0 {
		t.Errorf("oversized primary must not trigger fallback, got %d fallback hits", fbHits)
	}

	// 4) Unexpected HTTP 304 without an active catalog fails cleanly.
	t.Setenv("BERNIE_DATA_DIR", t.TempDir())
	srv304 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv304.Close()
	if _, err := Sync(context.Background(), srv304.URL); err == nil || !strings.Contains(err.Error(), "304") {
		t.Fatalf("expected unexpected 304 error without active catalog, got %v", err)
	}
}

type nopCloserStringReader struct{ *strings.Reader }

func (nopCloserStringReader) Close() error { return nil }

func ioNopCloser(s string) nopCloserStringReader {
	return nopCloserStringReader{strings.NewReader(s)}
}
