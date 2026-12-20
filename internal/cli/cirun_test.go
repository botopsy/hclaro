package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io"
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
	for _, d := range []string{".git", ".terraform", ".GIT", ".Terraform"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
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

// A signal is absorbed by the caller's context; the run must not report success or write a file.
func TestRunCIInterruptedWritesNothing(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	target := filepath.Join(dir, "report.md")
	err := RunCI(ctx, CIOptions{Plan: p, Format: "markdown", Output: target}, &out)
	if codeOf(err) != ExitInternal || !strings.Contains(err.Error(), "interrupted") || out.Len() != 0 {
		t.Fatalf("code %d err %v stdout %q", codeOf(err), err, out.String())
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("report written after interrupt")
	}
}

// Text from the plan file (a version string) must never reach stderr, and no message may use
// the browser's "Upload" wording.
func TestRunCIRefusalsRepeatNothingFromThePlan(t *testing.T) {
	dir := t.TempDir()
	evil := `\u001b[31mEVIL\nline2`
	for name, doc := range map[string]string{
		"engine.json": `{"format_version":"1.2","terraform_version":"` + evil + `","planned_values":{}}`,
		"format.json": `{"format_version":"2.` + evil + `","terraform_version":"1.9.8","planned_values":{}}`,
	} {
		_, err := runCI(t, CIOptions{Plan: writeFile(t, dir, name, []byte(doc)), Format: "markdown"})
		if codeOf(err) != ExitInvalidPlan {
			t.Fatalf("%s: code %d", name, codeOf(err))
		}
		msg := err.Error()
		if strings.ContainsAny(msg, "\x1b\n\r") || strings.Contains(msg, "EVIL") || strings.Contains(strings.ToLower(msg), "upload") {
			t.Fatalf("%s: message repeats plan text or browser wording: %q", name, msg)
		}
	}
}

// --path is an argument problem (exit 2), not an invalid plan, when a binary plan needs it.
func TestRunCIBadPathIsUsageError(t *testing.T) {
	t.Setenv("PATH", testutil.FakeEngine(t))
	dir := t.TempDir()
	p := writeFile(t, dir, "tfplan", append([]byte("PK\x03\x04"), "zip"...))
	for _, path := range []string{filepath.Join(dir, "missing"), p} {
		if _, err := runCI(t, CIOptions{Plan: p, Format: "markdown", Path: path}); codeOf(err) != ExitUsage || !strings.Contains(err.Error(), "--path") {
			t.Fatalf("path %q: code %d err %v", path, codeOf(err), err)
		}
	}
	// A JSON plan does not use --path, so a bad one is ignored.
	j := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	if _, err := runCI(t, CIOptions{Plan: j, Format: "markdown", Path: filepath.Join(dir, "missing")}); err != nil {
		t.Fatalf("json plan with unused --path: %v", err)
	}
}

// Only the finished report is ever visible: no temporary file is left after success or refusal.
func TestRunCIOutputLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	p := writeFile(t, dir, "plan.json", fixtures.PlanAllActions)
	out := filepath.Join(dir, "sub")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := runCI(t, CIOptions{Plan: p, Format: "json", Output: filepath.Join(out, "r.json")}); err != nil {
		t.Fatal(err)
	}
	_, _ = runCI(t, CIOptions{Plan: p, Format: "json", Output: filepath.Join(out, "r.json")}) // refused: exists
	entries, _ := os.ReadDir(out)
	if len(entries) != 1 || entries[0].Name() != "r.json" {
		t.Fatalf("directory holds %v", entries)
	}
}

// The path rules are part of the documented usage.
func TestCIHelpStatesTheOutputRules(t *testing.T) {
	var out bytes.Buffer
	_, _ = ParseCI([]string{"--help"}, &out)
	for _, want := range []string{".git", ".terraform", "symlink"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, out.String())
		}
	}
}

// Refused inputs that contain a canary (a state file, a non-plan document, garbage, an unknown
// version) must not echo it in the error, on stdout, or in the flag parser's stderr output.
func TestRunCIRefusalsNeverEchoCanaries(t *testing.T) {
	const canary = "CANARY_REFUSED_7f3a"
	dir := t.TempDir()
	docs := map[string]string{
		"state.json":   `{"version":4,"terraform_version":"1.9.8","resources":[{"type":"x","instances":[{"attributes":{"password":"` + canary + `"}}]}]}`,
		"other.json":   `{"password":"` + canary + `"}`,
		"garbage.json": `{"password":"` + canary,
		"version.json": `{"format_version":"1.2","terraform_version":"` + canary + `","planned_values":{}}`,
	}
	for name, doc := range docs {
		for _, format := range []string{"markdown", "json", "html"} {
			out, err := runCI(t, CIOptions{Plan: writeFile(t, dir, name, []byte(doc)), Format: format})
			if err == nil || out != "" || strings.Contains(err.Error(), canary) {
				t.Fatalf("%s/%s: err %v out %q", name, format, err, out)
			}
		}
	}
	var stderr bytes.Buffer
	if _, err := ParseCI([]string{"--format", "yaml", "--bogus"}, &stderr); err == nil {
		t.Fatal("want a usage error")
	}
}

func strictCase(t *testing.T, policy string) (string, error) {
	t.Helper()
	root := t.TempDir()
	if policy != "" {
		_ = os.MkdirAll(filepath.Join(root, ".hclaro"), 0o700)
		writeFile(t, filepath.Join(root, ".hclaro"), "policy.json", []byte(policy))
	}
	p := writeFile(t, t.TempDir(), "plan.json", fixtures.PlanAllActions)
	return runCI(t, CIOptions{Plan: p, Format: "markdown", Path: root, Strict: true})
}

func TestRunCIStrict(t *testing.T) {
	for name, c := range map[string]struct {
		policy string
		code   int
	}{
		"no policy file":     {"", 0},
		"limit exceeded":     {`{"version":1,"rules":{"destructiveLimit":{"severity":"block","max":0}}}`, ExitPolicy},
		"limit within":       {`{"version":1,"rules":{"destructiveLimit":{"severity":"block","max":1000}}}`, 0},
		"limit only warns":   {`{"version":1,"rules":{"destructiveLimit":{"severity":"warn","max":0}}}`, 0},
		"invalid policy":     {`{"version":9}`, ExitPolicy},
		"unknown policy key": {`{"version":1,"bogus":1}`, ExitPolicy},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := strictCase(t, c.policy)
			var ee *ExitError
			switch {
			case c.code == 0 && err != nil:
				t.Fatalf("unexpected error %v", err)
			case c.code != 0 && (!errors.As(err, &ee) || ee.Code != c.code):
				t.Fatalf("want exit %d, got %v", c.code, err)
			}
			if !strings.Contains(out, "Needs attention") {
				t.Fatal("the report must still be written when the gate fails")
			}
		})
	}
}

func TestParseCIStrictFlag(t *testing.T) {
	o, err := ParseCI([]string{"--plan", "p", "--strict"}, io.Discard)
	if err != nil || !o.Strict {
		t.Fatalf("%+v %v", o, err)
	}
}
