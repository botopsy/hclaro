package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"hclaro/fixtures"
	"hclaro/internal/engine"
	"hclaro/internal/operations"
	"hclaro/internal/provcheck"
	"hclaro/internal/workspace"
)

func provcheckHandler(t *testing.T, svc *provcheck.Service) http.Handler {
	t.Helper()
	s := workspace.New(workspace.Info{Project: "demo", Initialized: true})
	s.Load(context.Background(), &engine.Mock{VersionValue: "1.9.8", WorkspaceValue: "demo", JSON: fixtures.State}, "terraform", nil)
	return Handler(s, operations.New(s, nil, "", operations.Deps{}), nil, &Services{ProviderChecks: svc}, fstest.MapFS{"index.html": {Data: []byte("app")}}, host, session, csrf, "test")
}

const runBody = `{"engine":"terraform","sources":["registry.terraform.io/hashicorp/aws","example.com/acme/x"]}`

func TestProviderChecksOffByDefaultAndSendNothing(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	old := provcheck.Registries["terraform"]
	provcheck.Registries["terraform"] = srv.URL
	defer func() { provcheck.Registries["terraform"] = old }()

	for name, svc := range map[string]*provcheck.Service{"default": {}, "strict": {Strict: true}, "nil": nil} {
		h := provcheckHandler(t, svc)
		if w := doWith(h, "POST", "/api/v1/provider-checks/run", runBody); w.Code != 403 && w.Code != 404 {
			t.Errorf("%s: run answered %d", name, w.Code)
		}
		if w := doWith(h, "POST", "/api/v1/provider-checks/setting", `{"enabled":true}`); name != "default" && w.Code != 403 && w.Code != 404 {
			t.Errorf("%s: setting answered %d", name, w.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("%d registry calls while off", calls.Load())
	}
}

func TestProviderChecksOptInRunsOnlyOnRequest(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		w.Write([]byte(`{"versions":[{"version":"5.31.0"},{"version":"6.0.0-rc1"}]}`))
	}))
	defer srv.Close()
	old := provcheck.Registries["terraform"]
	provcheck.Registries["terraform"] = srv.URL
	defer func() { provcheck.Registries["terraform"] = old }()

	h := provcheckHandler(t, &provcheck.Service{})
	if w := doWith(h, "POST", "/api/v1/provider-checks/setting", `{"enabled":true}`); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	if len(paths) != 0 {
		t.Fatal("turning on made a request")
	}
	w := doWith(h, "POST", "/api/v1/provider-checks/run", runBody)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"latest":"5.31.0"`) || !strings.Contains(w.Body.String(), "Not checked: private source") {
		t.Fatalf("run: %d %s", w.Code, w.Body)
	}
	if len(paths) != 1 || paths[0] != "/v1/providers/hashicorp/aws/versions" {
		t.Fatalf("requests: %v", paths)
	}
	for _, bad := range []string{`{"engine":"x","sources":["a"]}`, `{"engine":"terraform","sources":[]}`, `{"engine":"terraform","sources":["a"],"extra":1}`} {
		if w := doWith(h, "POST", "/api/v1/provider-checks/run", bad); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}
