package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hclaro/fixtures"
	"hclaro/internal/history"
	"hclaro/internal/operations"
)

func TestArguments(t *testing.T) {
	o, err := Parse([]string{"--path", "./prod", "--port", "8080", "--engine", "tofu", "--no-browser"}, io.Discard)
	if err != nil || o.Path != "./prod" || o.Port != 8080 || o.Engine != "tofu" || !o.NoBrowser {
		t.Fatalf("%+v %v", o, err)
	}
	for _, args := range [][]string{{"--port", "-1"}, {"--port", "65536"}, {"--engine", "sh"}, {"extra"}, {"--wat"}} {
		if _, err := Parse(args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if _, err := Parse([]string{"--help"}, io.Discard); err != flag.ErrHelp {
		t.Fatal(err)
	}
	if o, err := Parse([]string{"--version"}, io.Discard); err != nil || !o.Version {
		t.Fatal(err)
	}
}

func TestHubArguments(t *testing.T) {
	o, err := Parse(nil, io.Discard)
	if err != nil || o.Hub || o.PathSet || o.Path != "." {
		t.Fatalf("%+v %v", o, err)
	}
	if o, _ := Parse([]string{"--hub"}, io.Discard); !o.Hub || o.PathSet {
		t.Fatalf("%+v", o)
	}
	if o, _ := Parse([]string{"--hub", "--path", "."}, io.Discard); !o.Hub || !o.PathSet {
		t.Fatalf("%+v", o)
	}
}

func TestExportHistory(t *testing.T) {
	if _, err := Parse([]string{"--export-history", "history.txt"}, io.Discard); err == nil {
		t.Fatal("accepted a .txt export")
	}
	if o, err := Parse([]string{"--export-history", "history.md"}, io.Discard); err != nil || o.ExportHistory != "history.md" {
		t.Fatalf("%+v %v", o, err)
	}
	config := t.TempDir()
	t.Setenv("HCLARO_CONFIG_DIR", config)
	store := history.Open(config, time.Now(), history.Sources{})
	t.Cleanup(store.Close)
	store.Record(operations.Record{Operation: operations.Operation{ID: strings.Repeat("a", 32), Kind: "plan", Status: operations.Failed, StartedAt: time.Now().UTC().Format(time.RFC3339), Diagnostic: &operations.Diagnostic{Code: "plan_failed", Message: "password=" + fixtures.Canary}}, Root: "/synthetic/net", Engine: "terraform", Final: true}.Event())
	out := filepath.Join(t.TempDir(), "history.json")
	var log strings.Builder
	// Export runs no server and reads no project, even when a path is given.
	if err := Run(context.Background(), Options{ExportHistory: out, Path: "/nonexistent"}, &log, "test"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), strings.Repeat("a", 32)) || strings.Contains(string(b), fixtures.Canary) || !strings.Contains(log.String(), "Wrote 1 operation(s)") {
		t.Fatalf("%v %s %s", err, b, log.String())
	}
	if err := Run(context.Background(), Options{ExportHistory: out}, io.Discard, "test"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("overwrote an existing export: %v", err)
	}
}

// Hub execution is on by default (OD-11); --no-hub-execution is the listed opt-out and the
// old --experimental-hub-execution opt-in is a hidden no-op that never turns it off.
func TestHubExecutionDefaultAndOptOut(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--experimental-hub-execution"}, true},
		{[]string{"--experimental-hub-execution=false"}, true},
		{[]string{"--no-hub-execution"}, false},
		{[]string{"--experimental-hub-execution", "--no-hub-execution"}, false},
	}
	for _, c := range cases {
		if o, err := Parse(c.args, io.Discard); err != nil || o.HubExecution != c.want {
			t.Fatalf("%v: hub execution %v, want %v (%v)", c.args, o.HubExecution, c.want, err)
		}
	}
	var help strings.Builder
	if _, err := Parse([]string{"-h"}, &help); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
	if strings.Contains(help.String(), "experimental-hub-execution") || !strings.Contains(help.String(), "-no-hub-execution") || !strings.Contains(help.String(), "-strict-local") || !strings.Contains(help.String(), "-export-history file") {
		t.Fatalf("help:\n%s", help.String())
	}
}

func TestStrictLocalArgument(t *testing.T) {
	if o, err := Parse([]string{}, io.Discard); err != nil || o.StrictLocal {
		t.Fatalf("strict local by default: %+v %v", o, err)
	}
	if o, err := Parse([]string{"--strict-local"}, io.Discard); err != nil || !o.StrictLocal {
		t.Fatalf("--strict-local: %+v %v", o, err)
	}
}

// The import collision check is opt-in on operations.Deps; the session must opt in, or an
// import of an object already managed under a catalogue ID (hashicorp/aws v5 records an RDS
// instance's import ID as identifier, not id) would be accepted.
func TestSessionDepsRefuseImportsOfManagedObjects(t *testing.T) {
	deps := sessionDeps(io.Discard, nil, func(string, string) uint64 { return 0 })
	if deps.StateIDs == nil || deps.Git == nil || deps.GitProbe == nil || deps.IdentityProbe == nil || deps.AuthEpoch == nil {
		t.Fatalf("session deps incomplete: %+v", deps)
	}
	ids, ok := deps.StateIDs("aws_db_instance", map[string]any{"id": "db-ABCDEFGHIJKLMNOPQRSTUVWXYZ", "identifier": "orders"})
	if !ok || !slices.Contains(ids, "orders") {
		t.Fatalf("state IDs %v %v", ids, ok)
	}
}

func TestNoUpdateCheck(t *testing.T) {
	if o, err := Parse(nil, io.Discard); err != nil || o.NoUpdateCheck {
		t.Fatalf("update check should be on by default: %+v %v", o, err)
	}
	if o, err := Parse([]string{"--no-update-check"}, io.Discard); err != nil || !o.NoUpdateCheck {
		t.Fatalf("flag: %+v %v", o, err)
	}
	t.Setenv("HCLARO_NO_UPDATE_CHECK", "1")
	if o, err := Parse(nil, io.Discard); err != nil || !o.NoUpdateCheck {
		t.Fatalf("env: %+v %v", o, err)
	}
}

func TestReviewPlanArguments(t *testing.T) {
	o, err := Parse([]string{"--review-plan", "plan.json"}, io.Discard)
	if err != nil || o.ReviewPlan != "plan.json" || !o.Hub || o.PathSet {
		t.Fatalf("%+v %v", o, err)
	}
	for _, args := range [][]string{
		{"--review-plan", "p.json", "--hub"},
		{"--review-plan", "p.json", "--path", "."},
		{"--review-plan", "p.json", "--export-history", "h.md"},
	} {
		if _, err := Parse(args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// --review-plan serves the plan with no project in the current folder and no engine on PATH, and
// leaves the configuration and temp folders as they were.
func TestReviewPlanRunsWithoutProjectOrEngine(t *testing.T) {
	work, cfg := t.TempDir(), t.TempDir()
	t.Chdir(work)
	t.Setenv("PATH", "")
	t.Setenv("HCLARO_CONFIG_DIR", cfg)
	t.Setenv("TMPDIR", work)
	file := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(file, fixtures.PlanAllActions, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{ReviewPlan: file, Hub: true, Path: ".", NoBrowser: true, NoUpdateCheck: true}, out, "test")
	}()
	var url string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && url == ""; time.Sleep(10 * time.Millisecond) {
		if m := regexp.MustCompile(`(http://\S+)#session=(\S+)`).FindStringSubmatch(out.String()); m != nil {
			url = m[0]
		}
	}
	if url == "" {
		t.Fatalf("no URL printed: %s", out.String())
	}
	base, token, _ := strings.Cut(url, "#session=")
	if !strings.Contains(base, "/plans/external/") {
		t.Fatalf("page %s", base)
	}
	req, _ := http.NewRequest("GET", strings.Split(base, "/plans/")[0]+"/api/v1/external-plans", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"plan.json"`) {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("temp/working folder: %v", entries)
	}
	if entries, _ := os.ReadDir(cfg); slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.Contains(e.Name(), "plan") }) {
		t.Fatalf("config folder: %v", entries)
	}
}

func TestReviewPlanRefusals(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	os.WriteFile(state, fixtures.State, 0o600)
	for name, file := range map[string]string{"missing": filepath.Join(dir, "none.json"), "state": state, "directory": dir} {
		err := Run(context.Background(), Options{ReviewPlan: file, Hub: true, NoBrowser: true}, io.Discard, "test")
		if err == nil || !strings.Contains(err.Error(), "--review-plan") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
