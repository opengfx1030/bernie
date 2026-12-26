package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func testEngineServer(t *testing.T, health, metrics string, withModels bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(health)) })
	if withModels {
		mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"data":[{"id":"org/model"}]}`))
		})
	}
	if metrics != "" {
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(metrics))
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func testServerPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestParseListen checks the /proc/net/tcp table parse: LISTEN only, the
// port is hexadecimal.
func TestParseListen(t *testing.T) {
	table := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode",
		"   0: 00000000:1F90 00000000:0000 0A 00000000:00000000 00000000 00000000  1000        0 1 1",
		"   1: 0100007F:46D6 0100007F:1F90 01 00000000:00000000 00000000 00000000  1000        0 2 1",
		"   2: 0100007F:0016 00000000:0000 0A 00000000:00000000 00000000 00000000     0        0 3 1",
		"garbage",
	}, "\n")
	got := ParseListen(strings.NewReader(table))
	want := []int{8080, 22}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("ParseListen = %v, want %v", got, want)
	}
}

// TestDetectPortsOn checks port probing and engine fingerprinting across
// hix2, radiance, llama.cpp (without /metrics) and generic OpenAI servers,
// while rejecting non-OpenAI HTTP servers lacking /v1/models.
func TestDetectPortsOn(t *testing.T) {
	hix := testEngineServer(t, `{"status":"ok","engine":"hix2","zero_rocm":true}`, "hix2_requests_active 1\nvllm:num_requests_running 1\n", true)
	rad := testEngineServer(t, `{"status":"ok","in_flight":0,"queue_cap":32}`, "radiance:decode_tokens_total 42\nvllm:num_requests_running 0\n", true)
	llama := testEngineServer(t, `{"status":"ok"}`, "", true)
	notEngine := testEngineServer(t, `{"status":"ok"}`, "some_other_metric 1\n", false)

	found := detectPortsOn(context.Background(), []int{
		testServerPort(t, hix),
		testServerPort(t, rad),
		testServerPort(t, llama),
		testServerPort(t, notEngine),
	})
	if len(found) != 3 {
		t.Fatalf("detected %+v, want 3", found)
	}
	byPort := map[int]Found{}
	for _, f := range found {
		byPort[f.Port] = f
	}
	if f := byPort[testServerPort(t, hix)]; f.Engine != "hix2" || !f.Metrics || f.Source != "port" {
		t.Errorf("hix2 = %+v", f)
	}
	if f := byPort[testServerPort(t, rad)]; f.Engine != "radiance" || !f.Metrics {
		t.Errorf("radiance = %+v", f)
	}
	if f := byPort[testServerPort(t, llama)]; f.Engine != "openai" || f.Metrics {
		t.Errorf("llama without metrics = %+v", f)
	}
}

// TestConnectDetectedAttaches checks that a detected engine becomes a
// foreign run, and that a second call returns the same run without a new
// record.
func TestConnectDetectedAttaches(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())
	srv := testEngineServer(t, `{"status":"ok","engine":"hix2","zero_rocm":true}`, "hix2_requests_active 0\n", true)
	port := testServerPort(t, srv)
	old := discoverEngines
	discoverEngines = func(context.Context) ([]Found, error) {
		return []Found{{URL: srv.URL, Port: port, Model: "org/model", Engine: "hix2", Healthy: true, Metrics: true}}, nil
	}
	t.Cleanup(func() { discoverEngines = old })

	rec, model, err := ConnectDetected(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rec == nil || !rec.Foreign || rec.Port != port || model != "org/model" || rec.ServerEngine != "hix2" || rec.Name != "hix2" {
		t.Fatalf("record %+v model %q", rec, model)
	}
	again, _, err := ConnectDetected(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if again == nil || again.Name != rec.Name {
		t.Errorf("second call = %+v", again)
	}
}

// TestFingerprintStrataAndTensorFold checks strata:/tensorfold: priority over
// vllm:, TensorFold /health detection and the Accept header sent on /metrics.
func TestFingerprintStrataAndTensorFold(t *testing.T) {
	if got := fingerprintEngine(nil, []byte("strata:tokens_total 1\nvllm:num_requests_running 0\n"), nil); got != "strata" {
		t.Errorf("strata metrics = %q, want strata", got)
	}
	if got := fingerprintEngine(nil, []byte("tensorfold:decode_tps 12\nvllm:num_requests_running 0\n"), nil); got != "tensorfold" {
		t.Errorf("tensorfold metrics = %q, want tensorfold", got)
	}
	if got := fingerprintEngine([]byte(`{"live":true,"backend":"rocm"}`), nil, nil); got != "tensorfold" {
		t.Errorf("tensorfold health = %q, want tensorfold", got)
	}

	var gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.Write([]byte(`{"status":"ok"}`))
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"org/strata-m"}]}`))
		case "/metrics":
			gotAccept = r.Header.Get("Accept")
			if strings.Contains(gotAccept, "text/plain") {
				w.Write([]byte("strata:requests_active 1\nvllm:num_requests_running 1\n"))
			} else {
				w.Write([]byte(`{"requests_active":1}`))
			}
		}
	}))
	t.Cleanup(srv.Close)

	f, ok := probeUnknownPort(context.Background(), testServerPort(t, srv))
	if !ok {
		t.Fatal("strata server was not detected")
	}
	if !strings.Contains(gotAccept, "text/plain") {
		t.Errorf("/metrics Accept = %q, want text/plain", gotAccept)
	}
	if f.Engine != "strata" || !f.Metrics {
		t.Errorf("strata Found = %+v", f)
	}
}
