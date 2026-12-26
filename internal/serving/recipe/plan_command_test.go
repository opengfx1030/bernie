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
