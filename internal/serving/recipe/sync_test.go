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
