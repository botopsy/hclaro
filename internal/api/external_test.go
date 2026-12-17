package api

import (
	"bytes"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"hclaro/fixtures"
	"hclaro/internal/assist"
	"hclaro/internal/engine/enginetest"
	"hclaro/internal/extplan"
	"hclaro/internal/security"
	"hclaro/internal/state"
)

const externalCanary = "DO_NOT_LEAK_HCLARO_TEST_SECRET"

func upload(s *hubServer, body []byte, opts ...opt) *httptest.ResponseRecorder {
	return s.do("POST", "/api/v1/external-plans?name=ci%2Fplan.json", string(body), opts...)
}

func openExternal(t *testing.T, s *hubServer) externalResponse {
	t.Helper()
	w := upload(s, fixtures.PlanAllActions)
	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	return decode[externalResponse](t, w)
}

func TestUploadLimitMatchesState(t *testing.T) {
	if security.MaxUpload != state.MaxBytes {
		t.Fatalf("security.MaxUpload %d != state.MaxBytes %d", security.MaxUpload, state.MaxBytes)
	}
}

func TestExternalPlanOpensReadOnly(t *testing.T) {
	s := newHubServer(t)
	p := openExternal(t, s)
	if p.External.Name != "plan.json" || p.External.Version == "" || p.Apply.Available || p.Apply.Code != "external_plan" || p.ArtifactSHA256 != "" || p.Workspace != "" || p.Source != nil || p.Context != nil {
		t.Fatalf("record: %+v %+v", p.External, p.Apply)
	}
	if len(p.Changes) == 0 || p.Summary["create"] == 0 {
		t.Fatalf("no review: %+v", p.Summary)
	}
	w := s.do("GET", "/api/v1/external-plans/"+p.ID, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"external"`) {
		t.Fatalf("get: %d %s", w.Code, w.Body)
	}
	var change string
	for id := range p.Details {
		change = id
		break
	}
	_ = change
	if w := s.do("GET", "/api/v1/external-plans/"+p.ID+"/changes/"+p.Changes[0].ID, ""); w.Code != 200 {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	if list := s.do("GET", "/api/v1/external-plans", ""); !strings.Contains(list.Body.String(), p.ID) {
		t.Fatalf("list: %s", list.Body)
	}
	if w := s.do("POST", "/api/v1/external-plans/"+p.ID+"/close", `{}`); w.Code != 200 {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/v1/external-plans/"+p.ID, ""); w.Code != 404 || refusal(w.Body.Bytes()) != "plan_not_found" {
		t.Fatalf("after close: %d %s", w.Code, w.Body)
	}
}

// No plan, apply, cost, import or discard route can name an external plan, in the launch
// project or any Hub context: each answers as if the plan did not exist, and nothing runs.
func TestNoRouteActsOnAnExternalPlan(t *testing.T) {
	s := newHubServer(t)
	s.hub.ScopedExecution = true
	cid := s.open(s.add("network").ID, "dev")
	p := openExternal(t, s)
	callsBefore := s.calls.Load()
	tried := 0
	// discard is registered through routesUnder but missing from dynamicRoutes' expansions.
	patterns := append(mutatingPatterns(t), "POST /api/v1/plans/{id}/discard", "POST /api/v1/contexts/{cid}/plans/{id}/discard")
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		if strings.Contains(path, "/external-plans") || !strings.Contains(path, "/plans/{id}") {
			continue
		}
		path = strings.NewReplacer("{id}", p.ID, "{cid}", cid).Replace(path)
		body := `{}`
		if strings.HasSuffix(path, "/apply") {
			body = `{"confirmationToken":"x","confirmation":"x"}`
		}
		w := s.do(method, path, body)
		if w.Code != 404 && w.Code != 409 && w.Code != 400 || w.Code >= 200 && w.Code < 300 {
			t.Errorf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		tried++
	}
	if tried < 9 {
		t.Fatalf("only %d plan routes tried; the pattern scan is broken", tried)
	}
	for _, path := range []string{"/api/v1/plans/" + p.ID, "/api/v1/contexts/" + cid + "/plans/" + p.ID, "/api/v1/plans/" + p.ID + "/changes/" + p.Changes[0].ID} {
		if w := s.do("GET", path, ""); w.Code != 404 {
			t.Errorf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	if n := s.calls.Load() - callsBefore; n != 0 {
		t.Fatalf("%d engine calls", n)
	}
	// The record's own mutating routes are exactly open and close.
	var own []string
	for _, pattern := range mutatingPatterns(t) {
		if strings.Contains(pattern, "/external-plans") {
			own = append(own, pattern)
		}
	}
	if strings.Join(own, ",") != "POST /api/v1/external-plans,POST /api/v1/external-plans/{id}/close" {
		t.Fatalf("external plan routes: %v", own)
	}
	for _, intent := range []string{"apply", "approval", "preflight", "discard", "cost-estimates", "import", "replace"} {
		if w := s.do("POST", "/api/v1/external-plans/"+p.ID+"/"+intent, `{}`); w.Code != 404 || refusal(w.Body.Bytes()) != "route_not_found" {
			t.Errorf("%s: %d %s", intent, w.Code, w.Body)
		}
	}
}

func TestExternalUploadRefusals(t *testing.T) {
	s := newHubServer(t)
	for name, tc := range map[string]struct {
		body []byte
		code int
		err  string
	}{
		"not json":      {[]byte("Plan: 1 to add"), 422, "not_a_plan"},
		"state":         {fixtures.State, 422, "state_not_plan"},
		"other json":    {[]byte(`{"a":1}`), 422, "not_a_plan"},
		"old engine":    {[]byte(`{"format_version":"1.2","terraform_version":"1.4.6","planned_values":{}}`), 422, "unsupported_engine"},
		"future format": {[]byte(`{"format_version":"2.0","terraform_version":"1.9.8","planned_values":{}}`), 422, "unsupported_format"},
	} {
		w := upload(s, tc.body)
		if w.Code != tc.code || refusal(w.Body.Bytes()) != tc.err || !strings.Contains(w.Body.String(), `"reason"`) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// A plan larger than the ordinary 16 KiB body limit is accepted; one over 64 MiB is not.
	padded := append(bytes.TrimSpace(fixtures.PlanNoChanges), bytes.Repeat([]byte(" "), 1<<20)...)
	if w := upload(s, padded); w.Code != 201 {
		t.Fatalf("1 MiB plan: %d %.200s", w.Code, w.Body)
	}
	if w := upload(s, bytes.Repeat([]byte(" "), state.MaxBytes+1)); w.Code != 413 {
		t.Fatalf("over the limit: %d %.200s", w.Code, w.Body)
	}
	// Every other route keeps the small body limit.
	if w := s.do("POST", "/api/v1/projects", strings.Repeat(" ", security.MaxBody+1)); w.Code != 413 {
		t.Fatalf("other route: %d", w.Code)
	}
}

func TestExternalUploadNeedsCredentials(t *testing.T) {
	s := newHubServer(t)
	body := fixtures.PlanNoChanges
	for name, tc := range map[string]struct {
		opt  opt
		code int
	}{
		"no csrf":        {without("X-Hclaro-CSRF"), 403},
		"wrong csrf":     {with("X-Hclaro-CSRF", "nope"), 403},
		"no token":       {without("Authorization"), 401},
		"foreign origin": {with("Origin", "http://evil.example"), 403},
		"cross-site":     {with("Sec-Fetch-Site", "cross-site"), 403},
		"not json":       {with("Content-Type", "text/plain"), 415},
		"form encoded":   {with("Content-Type", "application/x-www-form-urlencoded"), 415},
	} {
		if w := upload(s, body, tc.opt); w.Code != tc.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := s.do("GET", "/api/v1/external-plans", "", without("Authorization")); w.Code != 401 {
		t.Errorf("list without a token: %d", w.Code)
	}
	if w := s.do("GET", "/api/v1/external-plans", ""); strings.Contains(w.Body.String(), "plan_id") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("list: %v %s", w.Header(), w.Body)
	}
}

// Redaction is the one of local plans: the canary never appears in any response.
func TestExternalPlanIsRedacted(t *testing.T) {
	if !bytes.Contains(fixtures.PlanAllActions, []byte(externalCanary)) {
		t.Fatal("the fixture no longer carries the canary")
	}
	s := newHubServer(t)
	p := openExternal(t, s)
	responses := []string{
		s.do("GET", "/api/v1/external-plans/"+p.ID, "").Body.String(),
		s.do("GET", "/api/v1/external-plans", "").Body.String(),
		s.do("GET", "/api/v1/external-plans/"+p.ID+"/export?format=json", "").Body.String(),
		s.do("GET", "/api/v1/external-plans/"+p.ID+"/export?format=markdown", "").Body.String(),
	}
	for _, c := range p.Changes {
		responses = append(responses, s.do("GET", "/api/v1/external-plans/"+p.ID+"/changes/"+c.ID, "").Body.String())
	}
	for i, body := range responses {
		if strings.Contains(body, externalCanary) {
			t.Errorf("response %d leaks the canary", i)
		}
	}
	if w := s.do("GET", "/api/v1/external-plans/"+p.ID+"/export?format=pdf", ""); w.Code != 400 {
		t.Errorf("unknown format: %d", w.Code)
	}
	md := s.do("GET", "/api/v1/external-plans/"+p.ID+"/export?format=markdown", "")
	if !strings.Contains(md.Header().Get("Content-Disposition"), ".md") || !strings.Contains(md.Body.String(), "cannot apply it") {
		t.Errorf("markdown export: %v %s", md.Header(), md.Body)
	}
}

// Opening, reading, exporting and closing a plan writes nothing to the temp and config folders.
func TestExternalPlanWritesNothing(t *testing.T) {
	tmp, cfg := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("HCLARO_CONFIG_DIR", cfg)
	s := newHubServer(t)
	before := snapshot(t, s, tmp, cfg)
	p := openExternal(t, s)
	s.do("GET", "/api/v1/external-plans/"+p.ID+"/export?format=json", "")
	s.do("POST", "/api/v1/external-plans/"+p.ID+"/close", `{}`)
	if after := snapshot(t, s, tmp, cfg); len(after) != len(before) {
		t.Fatalf("upload wrote files: %v", after)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Fatalf("temp folder: %v", entries)
	}
}

func TestExternalStateMatch(t *testing.T) {
	s := newHubServer(t)
	p := openExternal(t, s)
	// No project and no context: nothing to compare with.
	if w := s.do("GET", "/api/v1/external-plans/"+p.ID+"/state-match", ""); !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatalf("no project: %d %s", w.Code, w.Body)
	}
	cid := s.open(s.add("network").ID, "dev")
	w := s.do("GET", "/api/v1/external-plans/"+p.ID+"/state-match?context="+cid, "")
	got := decode[struct {
		Available    bool
		Found, Total int
	}](t, w)
	if w.Code != 200 || !got.Available || got.Total == 0 || got.Found > got.Total {
		t.Fatalf("context: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/v1/external-plans/"+p.ID+"/state-match?context="+strings.Repeat("0", 64), ""); w.Code != 404 {
		t.Fatalf("closed context: %d %s", w.Code, w.Body)
	}
}

// Review with AI works on an external plan from the same preview as a local plan; the package
// names the file, not the open workspace, and carries no canary.
func TestExternalPlanAIPackage(t *testing.T) {
	s, root := newAssistServer(t, &enginetest.Fake{PlanJSON: fixtures.PlanAllActions})
	s.svc.External = extplan.New()
	s.enableAI()
	w := s.do("POST", "/api/v1/external-plans", string(fixtures.PlanAllActions))
	if w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	id := decode[externalResponse](t, w).ID
	p := build(t, s.do("POST", "/api/v1/ai/packages", `{"kind":"plan","planId":"`+id+`"}`))
	if p.Kind != assist.KindPlan || strings.Contains(p.Markdown, externalCanary) || strings.Contains(p.Markdown, root) || !strings.Contains(p.Markdown, "external plan") {
		t.Fatalf("package: %s", p.Markdown)
	}
	exportSame(t, s.do("POST", "/api/v1/ai/packages/"+p.SHA256+"/export", `{}`), p)
	s.do("POST", "/api/v1/external-plans/"+id+"/close", `{}`)
	wantError(t, s.do("POST", "/api/v1/ai/packages", `{"kind":"plan","planId":"`+id+`"}`), 404, "plan_not_found")
}
