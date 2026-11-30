package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"hclaro/fixtures"
	"hclaro/internal/engine"
	"hclaro/internal/operations"
	"hclaro/internal/workspace"
)

func setup() http.Handler {
	s := workspace.New(workspace.Info{Project: "demo", Initialized: true})
	s.Load(context.Background(), &engine.Mock{VersionValue: "1.9.8", WorkspaceValue: "demo", JSON: fixtures.State}, "terraform", nil)
	return Handler(s, operations.New(s, nil, "", operations.Deps{}), nil, nil, fstest.MapFS{"index.html": {Data: []byte("app")}}, "127.0.0.1:9273", strings.Repeat("a", 64), strings.Repeat("b", 64), "test")
}
func request(handler http.Handler, path, host, origin, token, method string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9273"+path, nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}
func TestLocalBoundary(t *testing.T) {
	h := setup()
	token := strings.Repeat("a", 64)
	for _, tc := range []struct {
		host, origin, token, method string
		code                        int
	}{
		{"127.0.0.1:9273", "", token, "GET", 200},
		{"127.0.0.1:9273", "http://127.0.0.1:9273", token, "GET", 200},
		{"evil.example:9273", "", token, "GET", 403},
		{"127.0.0.1:9273", "https://evil.example", token, "GET", 403},
		{"127.0.0.1:9273", "null", token, "GET", 403},
		{"127.0.0.1:9273", "", "", "GET", 401},
		{"127.0.0.1:9273", "", "wrong", "GET", 401},
		{"127.0.0.1:9273", "", token, "POST", 403},
	} {
		w := request(h, "/api/v1/workspace", tc.host, tc.origin, tc.token, tc.method)
		if w.Code != tc.code {
			t.Fatalf("%+v got %d", tc, w.Code)
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("CORS enabled")
		}
		if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing headers")
		}
	}
}
func TestResourcesAndSecretBoundary(t *testing.T) {
	h := setup()
	token := strings.Repeat("a", 64)
	get := func(path string) *httptest.ResponseRecorder {
		w := request(h, path, "127.0.0.1:9273", "", token, "GET")
		if strings.Contains(w.Body.String(), "DO_NOT_LEAK_HCLARO_TEST_SECRET") {
			t.Fatal("secret in response")
		}
		return w
	}
	for _, path := range []string{"/api/v1/workspace", "/api/v1/health", "/api/v1/resources?limit=200"} {
		if get(path).Code != 200 {
			t.Fatal(path)
		}
	}
	w := get("/api/v1/resources?module=module.compute&query=main%5B1%5D")
	var list struct {
		Resources []struct {
			ID string `json:"id"`
		}
		Total int `json:"total"`
	}
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || list.Total != 1 {
		t.Fatal(w.Body.String())
	}
	if get("/api/v1/resources/"+list.Resources[0].ID).Code != 200 {
		t.Fatal("detail missing")
	}
	for _, path := range []string{"/api/v1/resources?limit=10000", "/api/v1/resources?offset=-1", "/api/v1/resources?sort=evil", "/api/v1/resources?mode=execute"} {
		if get(path).Code != 400 {
			t.Fatal(path)
		}
	}
	for _, path := range []string{"/api/v1/apply", "/api/v1/imports", "/api/v1/execute", "/api/v1/plans/" + strings.Repeat("0", 32), "/api/v1/plans/not-an-id"} {
		if get(path).Code != 404 {
			t.Fatal(path)
		}
	}
	// Every resource detail, not just the first page, must be redacted.
	s := workspace.New(workspace.Info{Initialized: true})
	s.Load(context.Background(), &engine.Mock{VersionValue: "1.9.8", WorkspaceValue: "demo", JSON: fixtures.State}, "terraform", nil)
	for _, r := range s.Get().Index.Resources {
		if get("/api/v1/resources/"+r.ID).Code != 200 {
			t.Fatal(r.ID)
		}
	}
}

// A synthetic AWS state: the first instance's id is sensitive, so only the bucket gets a link.
const consoleState = `{"format_version":"1.0","values":{"root_module":{"resources":[
{"address":"aws_s3_bucket.b","mode":"managed","type":"aws_s3_bucket","name":"b","provider_name":"registry.terraform.io/hashicorp/aws","values":{"bucket":"my-bucket","region":"eu-west-1","arn":"arn:aws:s3:::my-bucket"},"sensitive_values":{}},
{"address":"aws_instance.i","mode":"managed","type":"aws_instance","name":"i","provider_name":"registry.terraform.io/hashicorp/aws","values":{"id":"i-1","region":"eu-west-1"},"sensitive_values":{"id":true}}]}}}`

func TestConsoleLinks(t *testing.T) {
	s := workspace.New(workspace.Info{Initialized: true})
	s.Load(context.Background(), &engine.Mock{VersionValue: "1.9.8", WorkspaceValue: "demo", JSON: []byte(consoleState)}, "terraform", nil)
	token := strings.Repeat("a", 64)
	handler := func(on bool) http.Handler {
		return Handler(s, operations.New(s, nil, "", operations.Deps{}), nil, &Services{ConsoleLinks: on}, fstest.MapFS{"index.html": {Data: []byte("app")}}, "127.0.0.1:9273", token, strings.Repeat("b", 64), "test")
	}
	for _, tc := range []struct {
		on    bool
		query string
		want  map[string]bool // address -> has link
	}{
		{true, "?console=1", map[string]bool{"aws_s3_bucket.b": true, "aws_instance.i": false}},
		{true, "", map[string]bool{"aws_s3_bucket.b": false}},            // the setting is off in the browser
		{false, "?console=1", map[string]bool{"aws_s3_bucket.b": false}}, // strict local-only
	} {
		for _, r := range s.Get().Index.Resources {
			want, ok := tc.want[r.Address]
			if !ok {
				continue
			}
			w := request(handler(tc.on), "/api/v1/resources/"+r.ID+tc.query, "127.0.0.1:9273", "", token, "GET")
			var body struct {
				Console *struct{ URL string } `json:"console"`
			}
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || (body.Console != nil) != want || (want && body.Console.URL != "https://console.aws.amazon.com/s3/buckets/my-bucket?region=eu-west-1") {
				t.Fatalf("%+v %s: %s", tc, r.Address, w.Body.String())
			}
		}
	}
}

func TestResourceDetailAzureTenant(t *testing.T) {
	const id = "/subscriptions/00000000-1111-2222-3333-444444444444/resourceGroups/rg/providers/Microsoft.Storage/storageAccounts/st"
	state := `{"format_version":"1.0","values":{"root_module":{"resources":[{"address":"azurerm_storage_account.s","mode":"managed","type":"azurerm_storage_account","name":"s","provider_name":"registry.terraform.io/hashicorp/azurerm","values":{"id":"` + id + `"},"sensitive_values":{}}]}}}`
	s := workspace.New(workspace.Info{Initialized: true})
	s.Load(context.Background(), &engine.Mock{VersionValue: "1.9.8", WorkspaceValue: "demo", JSON: []byte(state)}, "terraform", nil)
	rid := s.Get().Index.Resources[0].ID
	for tenant, want := range map[string]string{
		"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee": "https://portal.azure.com/#@aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/resource" + id,
		"":                                     "https://portal.azure.com/#@/resource" + id,
	} {
		w := httptest.NewRecorder()
		resourceDetail(w, s.Get(), rid, true, tenant)
		var body struct{ Console struct{ URL, Cloud string } }
		if json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Console.URL != want || body.Console.Cloud != "azure" {
			t.Fatalf("tenant %q: %s", tenant, w.Body.String())
		}
	}
}
