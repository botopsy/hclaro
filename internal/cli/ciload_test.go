package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hclaro/fixtures"
	"hclaro/internal/plan"
	"hclaro/internal/state"
	"hclaro/internal/testutil"
)

func codeOf(err error) int {
	var e *ExitError
	if errors.As(err, &e) {
		return e.Code
	}
	return -1
}

func writeFile(t *testing.T, dir, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadPlanJSONFixtures(t *testing.T) {
	for _, e := range []string{"terraform-1.5.5", "terraform-1.5.7", "terraform-1.17.2", "tofu-1.6.3", "tofu-1.13.9"} {
		p := filepath.Join("..", "..", "fixtures", "engines", e, "plan.json")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		want, err := plan.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		rec, err := loadPlan(context.Background(), CIOptions{Plan: p})
		if err != nil {
			t.Fatalf("%s: %v", e, err)
		}
		if len(rec.Review.Changes) != len(want.Changes) || len(rec.Review.Details) != len(want.Details) {
			t.Fatalf("%s: changes %d, want %d", e, len(rec.Review.Changes), len(want.Changes))
		}
	}
}

func TestLoadPlanBinary(t *testing.T) {
	t.Setenv("PATH", testutil.FakeEngine(t))
	dir := t.TempDir()
	writeFile(t, dir, "tfplan", append([]byte("PK\x03\x04"), "zip bytes"...))
	// A relative --plan must still reach the engine as an absolute path.
	t.Chdir(dir)
	rec, err := loadPlan(context.Background(), CIOptions{Plan: "tfplan", Path: dir, Engine: "terraform"})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := plan.Parse(fixtures.PlanAllActions)
	if len(rec.Review.Changes) != len(want.Changes) {
		t.Fatalf("changes %d, want %d", len(rec.Review.Changes), len(want.Changes))
	}
}

func TestLoadPlanBinaryFailuresAreFixed(t *testing.T) {
	dir := t.TempDir()
	leak := writeFile(t, dir, "leak", []byte("PK\x03\x04 fake:leak PLAN-CONTENT-CANARY"))
	t.Run("engine stderr", func(t *testing.T) {
		t.Setenv("PATH", testutil.FakeEngine(t))
		_, err := loadPlan(context.Background(), CIOptions{Plan: leak, Path: dir})
		if codeOf(err) != ExitInvalidPlan {
			t.Fatalf("code %d: %v", codeOf(err), err)
		}
		for _, bad := range []string{"ENGINE-STDERR-CANARY", "PLAN-CONTENT-CANARY", "synthetic"} {
			if strings.Contains(err.Error(), bad) {
				t.Fatalf("message leaks %q: %v", bad, err)
			}
		}
		for _, want := range []string{"same engine", "initialized directory"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("message lacks %q: %v", want, err)
			}
		}
	})
	t.Run("no engine on PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := loadPlan(context.Background(), CIOptions{Plan: leak, Path: dir})
		if codeOf(err) != ExitInvalidPlan || !strings.Contains(err.Error(), "same engine") {
			t.Fatalf("code %d: %v", codeOf(err), err)
		}
	})
}

func TestLoadPlanRefusals(t *testing.T) {
	dir := t.TempDir()
	big := append([]byte(`{"format_version":"1.2","terraform_version":"1.9.8","planned_values":{}}`), bytes.Repeat([]byte(" "), state.MaxBytes)...)
	files := map[string][]byte{
		"state.json":   fixtures.State,
		"nonplan.json": []byte(`{"hello":1}`),
		"badfmt.json":  []byte(`{"format_version":"2.0","terraform_version":"1.9.8","planned_values":{}}`),
		"badeng.json":  []byte(`{"format_version":"1.2","terraform_version":"0.12.0","planned_values":{}}`),
		"big.json":     big,
		"text.txt":     []byte("Plan: 1 to add"),
		"empty":        nil,
	}
	for name, b := range files {
		writeFile(t, dir, name, b)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "linkdir")); err != nil {
		t.Skip("symlinks unavailable")
	}
	tests := []struct {
		plan string
		code int
		msg  string
	}{
		{"state.json", 3, "state document"},
		{"nonplan.json", 3, "not a plan"},
		{"badfmt.json", 3, "format version"},
		{"badeng.json", 3, "engine version"},
		{"big.json", 3, "limit"},
		{"text.txt", 3, "not a plan"},
		{"empty", 3, "not a plan"},
		{"missing.json", 2, "does not exist"},
		{"", 2, "not a regular file"},
		{"linkdir", 2, "not a regular file"},
	}
	before, _ := os.ReadDir(dir)
	for _, tc := range tests {
		_, err := loadPlan(context.Background(), CIOptions{Plan: filepath.Join(dir, tc.plan)})
		if err == nil || codeOf(err) != tc.code || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%q: code %d err %v, want %d %q", tc.plan, codeOf(err), err, tc.code, tc.msg)
		}
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Fatalf("files created: %d -> %d", len(before), len(after))
	}
}

func TestLoadPlanWritesNothing(t *testing.T) {
	t.Setenv("PATH", testutil.FakeEngine(t))
	dir := t.TempDir()
	bin := writeFile(t, dir, "tfplan", []byte("PK\x03\x04x"))
	js := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	before, _ := os.ReadDir(dir)
	for _, p := range []string{bin, js} {
		if _, err := loadPlan(context.Background(), CIOptions{Plan: p, Path: dir}); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Fatalf("files created: %d -> %d", len(before), len(after))
	}
}
