package bench

import (
	"testing"
)

func TestImportResult(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())

	raw := `{"model":"m","options":{"input_len":1024,"output_len":128},"cells":[{"concurrency":1,"num_prompts":2,"completed":2,"output_tok_s":55.5}]}`
	r, path, err := Import([]byte(raw))
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if r.ID == "" || path == "" || r.Time.IsZero() {
		t.Fatalf("missing defaults: id=%q path=%q time=%v", r.ID, path, r.Time)
	}
	got, err := Get(r.ID)
	if err != nil || len(got.Cells) != 1 || got.Cells[0].OutputTokS != 55.5 {
		t.Fatalf("Get(%s) = %+v, %v", r.ID, got, err)
	}
	for _, bad := range []string{
		`{`,
		`{"cells":[]}`,
		`{"id":"../escape","cells":[{"concurrency":1}]}`,
	} {
		if _, _, err := Import([]byte(bad)); err == nil {
			t.Errorf("Import(%s) should fail", bad)
		}
	}
}
