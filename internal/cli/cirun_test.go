package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hclaro/fixtures"
	"hclaro/internal/testutil"
)

func runCI(t *testing.T, o CIOptions) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := RunCI(context.Background(), o, &out)
	return out.String(), err
}

func TestRunCIFormats(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	md, err := runCI(t, CIOptions{Plan: p, Format: "markdown"})
	if err != nil || !strings.HasPrefix(md, "# Hclaro plan review") {
		t.Fatalf("markdown: %v\n%.200s", err, md)
	}
	html, err := runCI(t, CIOptions{Plan: p, Format: "html"})
	if err != nil || !strings.HasPrefix(strings.ToLower(html), "<!doctype html>") {
		t.Fatalf("html: %v\n%.200s", err, html)
	}
	js, err := runCI(t, CIOptions{Plan: p, Format: "json"})
	var doc struct{ Schema string }
	if err != nil || json.Unmarshal([]byte(js), &doc) != nil || doc.Schema != "hclaro.ci/v1" {
		t.Fatalf("json: %v\n%.200s", err, js)
	}
}

// A plan with destructive changes still exits 0 (ADR-6).
func TestRunCIDestructivePlanSucceeds(t *testing.T) {
	p := writeFile(t, t.TempDir(), "plan.json", fixtures.PlanAllActions)
	out, err := runCI(t, CIOptions{Plan: p, Format: "markdown"})
	if err != nil || !strings.Contains(out, "Needs attention") {
		t.Fatalf("err %v, attention section missing", err)
	}
}

func TestRunCIBinaryPlan(t *testing.T) {
	t.Setenv("PATH", testutil.FakeEngine(t))
	p := writeFile(t, t.TempDir(), "tfplan", append([]byte("PK\x03\x04"), "zip"...))
	out, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Path: t.TempDir()})
	if err != nil || !strings.Contains(out, "## Summary") {
		t.Fatalf("%v\n%.200s", err, out)
	}
}

func TestRunCIInvalidPlanExitsThreeWithCLIWording(t *testing.T) {
	dir := t.TempDir()
	for name, b := range map[string][]byte{"state.json": fixtures.State, "other.json": []byte(`{"a":1}`)} {
		out, err := runCI(t, CIOptions{Plan: writeFile(t, dir, name, b), Format: "markdown"})
		if codeOf(err) != ExitInvalidPlan || out != "" {
			t.Fatalf("%s: code %d out %q", name, codeOf(err), out)
		}
		if strings.Contains(strings.ToLower(err.Error()), "upload") {
			t.Fatalf("%s: browser wording in %q", name, err)
		}
	}
}

func TestRunCIOutputFile(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	target := filepath.Join(dir, "report.md")
	out, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Output: target})
	if err != nil || out != "" {
		t.Fatalf("err %v, stdout %q", err, out)
	}
	if b, err := os.ReadFile(target); err != nil || !strings.HasPrefix(string(b), "# Hclaro plan review") {
		t.Fatalf("report file: %v", err)
	}
	// An existing file is never replaced.
	if _, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Output: target}); codeOf(err) != ExitUsage {
		t.Fatalf("existing file: code %d", codeOf(err))
	}
	// A symlink is never followed, even a dangling one.
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(filepath.Join(dir, "elsewhere.md"), link); err == nil {
		if _, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Output: link}); codeOf(err) != ExitUsage {
			t.Fatalf("symlink: code %d", codeOf(err))
		}
		if _, err := os.Stat(filepath.Join(dir, "elsewhere.md")); err == nil {
			t.Fatal("wrote through the symlink")
		}
	}
	// .git and .terraform directories and missing directories are refused.
	for _, d := range []string{".git", ".terraform"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Output: filepath.Join(dir, d, "r.md")}); codeOf(err) != ExitUsage {
			t.Fatalf("%s: code %d", d, codeOf(err))
		}
	}
	if _, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Output: filepath.Join(dir, "nodir", "r.md")}); codeOf(err) != ExitUsage {
		t.Fatalf("missing dir: code %d", codeOf(err))
	}
}

// A refused plan must not create the output file.
func TestRunCIFailureLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "report.md")
	if _, err := runCI(t, CIOptions{Plan: writeFile(t, dir, "state.json", fixtures.State), Format: "markdown", Output: target}); err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("output file created for a refused plan")
	}
}

// The headless path must not be able to start a server: cirun.go imports no HTTP or API package.
func TestRunCIImportsNoServer(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "cirun.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range f.Imports {
		if path := strings.Trim(im.Path.Value, `"`); strings.HasPrefix(path, "net") || strings.HasSuffix(path, "/internal/api") || strings.HasSuffix(path, "/internal/ui") {
			t.Errorf("cirun.go imports %s", path)
		}
	}
}

// The report is meant to be pasted into a pull-request comment (65,536 characters).
func TestRunCIMarkdownFitsAComment(t *testing.T) {
	p := writeFile(t, t.TempDir(), "plan.json", fixtures.PlanAllActions)
	out, err := runCI(t, CIOptions{Plan: p, Format: "markdown"})
	if err != nil || len(out) > 65536 {
		t.Fatalf("err %v, %d bytes", err, len(out))
	}
}
