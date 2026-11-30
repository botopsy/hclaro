package provcheck

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

type noNetwork struct{ calls atomic.Int32 }

func (n *noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	n.calls.Add(1)
	return nil, errors.New("network used")
}

func fake(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	old := Registries["terraform"]
	Registries["terraform"] = srv.URL
	t.Cleanup(func() { srv.Close(); Registries["terraform"] = old })
}

func TestCheckLatestStableOnly(t *testing.T) {
	var paths []string
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || len(r.Header.Get("User-Agent")) > 40 {
			t.Errorf("unexpected headers %v", r.Header)
		}
		w.Write([]byte(`{"versions":[{"version":"5.9.0"},{"version":"5.31.0"},{"version":"6.0.0-beta1"},{"version":"5.30.9"}]}`))
	})
	s := &Service{}
	got := s.Check(context.Background(), "terraform", []string{"registry.terraform.io/hashicorp/aws", "example.com/acme/thing", "terraform.local/local/x", "bad source"})
	if got[0].Latest != "5.31.0" {
		t.Fatalf("latest = %+v", got[0])
	}
	for _, r := range got[1:] {
		if r.Skipped == "" || r.Latest != "" {
			t.Errorf("not skipped: %+v", r)
		}
	}
	if got[1].Skipped != "Not checked: private source" || len(paths) != 1 || paths[0] != "/v1/providers/hashicorp/aws/versions?" {
		t.Fatalf("got %+v, paths %v", got, paths)
	}
}

func TestCheckFailuresAreNotChecked(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"500": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 500) },
		"oversized": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"versions":[],"x":"` + strings.Repeat("a", maxBody) + `"}`))
		},
		"garbage": func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) },
		"no stable": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"versions":[{"version":"1.0.0-rc1"}]}`))
		},
	} {
		fake(t, h)
		got := (&Service{}).Check(context.Background(), "terraform", []string{"registry.terraform.io/hashicorp/aws"})
		if got[0].Latest != "" || got[0].Error == "" {
			t.Errorf("%s: %+v", name, got[0])
		}
	}
}

func TestOffMeansNoNetwork(t *testing.T) {
	n := &noNetwork{}
	for _, s := range []*Service{nil, {Strict: true, Client: &http.Client{Transport: n}}, {Client: &http.Client{Transport: n}}} {
		if s.Enabled() {
			t.Errorf("%+v enabled", s)
		}
	}
	if err := (&Service{Strict: true}).SetEnabled(true); err == nil {
		t.Error("strict local-only allowed turning on")
	}
	if n.calls.Load() != 0 {
		t.Error("network used")
	}
}

func TestPrefsPersistOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	s := &Service{}
	s.UsePrefs(dir)
	if s.Enabled() {
		t.Fatal("on by default")
	}
	if err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	again := &Service{}
	again.UsePrefs(dir)
	if !again.Enabled() {
		t.Fatal("not persisted")
	}
	// Windows has no Unix permission bits.
	if fi, _ := os.Stat(filepath.Join(dir, prefsFile)); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	strict := &Service{Strict: true}
	strict.UsePrefs(dir)
	if strict.Enabled() {
		t.Fatal("strict local-only read the saved switch as on")
	}
}
