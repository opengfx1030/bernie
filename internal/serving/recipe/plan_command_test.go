package recipe

import (
	"reflect"
	"strings"
	"testing"
)

func TestCommandRecipeValidationPlanAndList(t *testing.T) {
	s := set(t, map[string]string{
		"cmd-ok": `schema: 1
name: Native Serve
status: reference
engine: hix2
command: ["${BIN}", "serve"]
requires: {arch: [gfx1030], gpus: 1}
inputs:
  BIN: {default: hix2}
  MODEL_PATH: {required: true, path: true}
model: {source: "${MODEL_PATH}", served_name: ignored, revision: rev1}
args: {model: "${MODEL_PATH}", host: 0.0.0.0, port: 9100, metrics: true}
`,
		"cmd-explicit": `schema: 1
name: Explicit Command
status: reference
entrypoint: command
engine: radiance
command: ["radiance-server"]
requires: {arch: [gfx1030], gpus: 1}
model: {source: /m}
`,
		"cmd-bad-ep": `schema: 1
name: Bad EP
status: reference
entrypoint: api
command: ["hix2", "serve"]
requires: {arch: [gfx1030], gpus: 1}
model: {source: /m}
`,
		"cmd-empty-bin": `schema: 1
name: Empty Bin
status: reference
command: ["   "]
requires: {arch: [gfx1030], gpus: 1}
model: {source: /m}
`,
		"cmd-bad-ref": `schema: 1
name: Bad Ref
status: reference
command: ["${MISSING}", "serve"]
requires: {arch: [gfx1030], gpus: 1}
model: {source: /m}
`,
	})
	for _, tc := range []struct{ id, want string }{
		{"cmd-bad-ep", "entrypoint: want command"},
		{"cmd-empty-bin", "command[0]: must not be empty"},
		{"cmd-bad-ref", "command[0]: unknown input ${MISSING}"},
	} {
		r, err := s.Resolve(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		errs := strings.Join(Validate(r), "; ")
		if !strings.Contains(errs, tc.want) {
			t.Errorf("%s: errs = %q, want %q", tc.id, errs, tc.want)
		}
	}

	r, err := s.Resolve("cmd-ok")
	if err != nil {
		t.Fatal(err)
	}
	if errs := Validate(r); len(errs) > 0 {
		t.Fatalf("cmd-ok validate: %v", errs)
	}
	modelDir := t.TempDir()
	p, err := BuildPlan(r, PlanOptions{Sets: []string{"BIN=/opt/hix2", "MODEL_PATH=" + modelDir}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Engine != "hix2" || p.Entrypoint != "command" {
		t.Errorf("engine/entrypoint = %q/%q, want hix2/command", p.Engine, p.Entrypoint)
	}
	if !reflect.DeepEqual(p.Command, []string{"/opt/hix2", "serve"}) {
		t.Errorf("command = %q", p.Command)
	}
	wantArgs := []string{"--host", "0.0.0.0", "--metrics", "--model", modelDir, "--port", "9100"}
	if !reflect.DeepEqual(p.Args, wantArgs) {
		t.Errorf("args:\n got %q\nwant %q", p.Args, wantArgs)
	}
	if p.Host != "0.0.0.0" || p.Port != 9100 {
		t.Errorf("host/port = %q/%d, want 0.0.0.0/9100", p.Host, p.Port)
	}

	listing := List(s, Host{}, true)
	got := map[string]ListEntry{}
	for _, e := range listing.Recipes {
		got[e.ID] = e
	}
	if e := got["cmd-ok"]; e.Engine != "hix2" || e.Entrypoint != "command" {
		t.Errorf("cmd-ok list entry = %+v", e)
	}
	if e := got["cmd-explicit"]; e.Engine != "radiance" || e.Entrypoint != "command" {
		t.Errorf("cmd-explicit list entry = %+v", e)
	}
}

func TestCommandEnginesStrataAndTensorFold(t *testing.T) {
	s := set(t, map[string]string{
		"strata-ok": `schema: 1
name: Strata
status: reference
engine: strata
command: ["strata"]
requires: {arch: [gfx1030, gfx1100], gpus: 1}
model: {source: /m/st}
args: {model: /m/st, host: 127.0.0.1, port: 18220}
`,
		"tf-ok": `schema: 1
name: TensorFold
status: reference
engine: tensorfold
command: ["tensorfold", "serve"]
requires: {arch: [gfx1030, gfx1100], gpus: 1}
model: {source: /m/tf}
args: {model: /m/tf, host: 127.0.0.1, port: 8080}
`,
		"bad-engine": `schema: 1
name: Bad
status: reference
engine: unknown
command: ["unknown"]
requires: {arch: [gfx1030], gpus: 1}
model: {source: /m}
`,
	})
	for _, tc := range []struct {
		id, engine string
		cmd        []string
		port       int
	}{
		{"strata-ok", "strata", []string{"strata"}, 18220},
		{"tf-ok", "tensorfold", []string{"tensorfold", "serve"}, 8080},
	} {
		r, err := s.Resolve(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if errs := Validate(r); len(errs) > 0 {
			t.Fatalf("%s validate: %v", tc.id, errs)
		}
		p, err := BuildPlan(r, PlanOptions{})
		if err != nil {
			t.Fatalf("%s plan: %v", tc.id, err)
		}
		if p.Engine != tc.engine || p.Entrypoint != "command" || !reflect.DeepEqual(p.Command, tc.cmd) || p.Port != tc.port {
			t.Errorf("%s plan = engine:%q ep:%q cmd:%q port:%d", tc.id, p.Engine, p.Entrypoint, p.Command, p.Port)
		}
	}
	bad, err := s.Resolve("bad-engine")
	if err != nil {
		t.Fatal(err)
	}
	errs := strings.Join(Validate(bad), "; ")
	if !strings.Contains(errs, "strata, tensorfold or llama.cpp") {
		t.Errorf("bad-engine errs = %q", errs)
	}
}
