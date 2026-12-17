package extplan

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hclaro/fixtures"
	"hclaro/internal/plan"
	"hclaro/internal/state"
)

func refusalCode(err error) string {
	var r *RefusalError
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// Each recorded engine plan opens with the same counts as plan.Parse gives a local plan.
func TestRecordedPlansOpenLikeLocalPlans(t *testing.T) {
	for _, engine := range []string{"terraform-1.5.5", "terraform-1.5.7", "terraform-1.17.2", "tofu-1.6.3", "tofu-1.13.9"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "fixtures", "engines", engine, "plan.json"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := plan.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := New().Add("plan.json", raw)
		if err != nil {
			t.Fatalf("%s: %v", engine, err)
		}
		if len(rec.Review.Changes) != len(want.Changes) || len(rec.Review.Details) != len(want.Details) {
			t.Fatalf("%s: changes %d/%d", engine, len(rec.Review.Changes), len(want.Changes))
		}
		for a, n := range want.Summary {
			if rec.Review.Summary[a] != n {
				t.Fatalf("%s: summary %s %d, want %d", engine, a, rec.Review.Summary[a], n)
			}
		}
	}
}

func TestRefusals(t *testing.T) {
	big := append([]byte(`{"format_version":"1.2","terraform_version":"1.9.8","planned_values":{}}`), bytes.Repeat([]byte(" "), state.MaxBytes)...)
	for name, tc := range map[string]struct {
		raw  []byte
		code string
	}{
		"not json":          {[]byte("Plan: 1 to add"), "not_a_plan"},
		"json, not a plan":  {[]byte(`{"hello":1}`), "not_a_plan"},
		"state document":    {fixtures.State, "state_not_plan"},
		"format 2":          {[]byte(`{"format_version":"2.0","terraform_version":"1.9.8","planned_values":{}}`), "unsupported_format"},
		"engine 1.4":        {[]byte(`{"format_version":"1.2","terraform_version":"1.4.6","planned_values":{}}`), "unsupported_engine"},
		"engine 2.0":        {[]byte(`{"format_version":"1.2","terraform_version":"2.0.0","planned_values":{}}`), "unsupported_engine"},
		"no engine version": {[]byte(`{"format_version":"1.2","planned_values":{}}`), "unsupported_engine"},
		"over the limit":    {big, "plan_too_large"},
	} {
		if _, err := New().Add("x.json", tc.raw); refusalCode(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}
	if _, err := New().Add("x.json", []byte(`{"format_version":"1.2","terraform_version":"1.4.6","planned_values":{}}`)); !strings.Contains(err.Error(), "Terraform 1.5") {
		t.Errorf("unsupported engine message does not name the range: %v", err)
	}
}

func TestExpiryReplacementAndClose(t *testing.T) {
	s := New()
	now := time.Now()
	s.now = func() time.Time { return now }
	first, err := s.Add(`C:\ci\out\plan.json`, fixtures.PlanNoChanges)
	if err != nil {
		t.Fatal(err)
	}
	if first.Name != "plan.json" {
		t.Fatalf("name %q keeps a path", first.Name)
	}
	if _, ok := s.Get(first.ID); !ok {
		t.Fatal("record missing")
	}
	now = now.Add(TTL - time.Second)
	if _, ok := s.Get(first.ID); !ok {
		t.Fatal("record expired early")
	}
	now = now.Add(2 * time.Second)
	if _, ok := s.Get(first.ID); ok {
		t.Fatal("record outlived the hour")
	}
	var last *Record
	for i := 0; i < MaxRecords+2; i++ {
		last, _ = s.Add("p.json", fixtures.PlanNoChanges)
	}
	if len(s.List()) != MaxRecords {
		t.Fatalf("%d records kept", len(s.List()))
	}
	if !s.Close(last.ID) || s.Close(last.ID) {
		t.Fatal("close must succeed once")
	}
	if _, ok := s.Get(last.ID); ok {
		t.Fatal("closed record still served")
	}
}

// Nothing is written: the store keeps no raw bytes and creates no file.
func TestUploadWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("HCLARO_CONFIG_DIR", dir)
	s := New()
	rec, err := s.Add("plan.json", fixtures.PlanAllActions)
	if err != nil {
		t.Fatal(err)
	}
	s.Close(rec.ID)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("upload left %d entries in the temp and config folder", len(entries))
	}
}
