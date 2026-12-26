package eval

import "testing"

func TestImportResult(t *testing.T) {
	t.Setenv("BERNIE_STATE_DIR", t.TempDir())

	raw := `{"options":{"models":["m"],"suite":"smoke"},"cases":[{"model":"m","case_id":"c1","track":"recall","status":"pass"}]}`
	r, path, err := Import([]byte(raw))
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if r.ID == "" || path == "" || r.Status != "done" || r.Time.IsZero() {
		t.Fatalf("missing defaults: %+v %q", r, path)
	}
	got, err := Get(r.ID)
	if err != nil || len(got.Cases) != 1 || len(got.Summary) != 1 || got.Summary[0].Passed != 1 {
		t.Fatalf("Get(%s) = %+v, %v", r.ID, got, err)
	}
	for _, bad := range []string{
		`{`,
		`{"cases":[]}`,
		`{"id":"a/b","cases":[{"model":"m","case_id":"c1","status":"pass"}]}`,
	} {
		if _, _, err := Import([]byte(bad)); err == nil {
			t.Errorf("Import(%s) should fail", bad)
		}
	}
}
