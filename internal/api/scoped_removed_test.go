package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hclaro/internal/imports"
	"hclaro/internal/projects"
)

// Tests for the removed-block write (M36-02): a preview and a write belong to one Hub workspace,
// write one new file in its root and plan nothing.

const removedRequest = `{"addresses":["aws_s3_bucket.dev_logs"]}`

type scopedRemovedPreview struct {
	imports.RemovedPreview
	Scope projects.ScopeView `json:"scope"`
}

func removedStart(p scopedRemovedPreview) string {
	return `{"addresses":["aws_s3_bucket.dev_logs"],"previewSha256":"` + p.SHA256 + `","acknowledgeWrite":true}`
}

func TestScopedRemovedWritesOnlyInItsRootAndPlansNothing(t *testing.T) {
	s := newScopedServer(t)
	a := s.openLoaded("network", "dev", "")
	prod := s.openLoaded("network", "prod", "")
	b := s.openLoaded("platform", "default", "")
	w := s.do("POST", "/api/v1/contexts/"+a+"/removals/preview", removedRequest)
	if w.Code != 200 {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	p := decode[scopedRemovedPreview](t, w)
	if p.Blocked || p.Scope.ContextID != a || !strings.Contains(p.Content, "from = aws_s3_bucket.dev_logs") || !strings.Contains(p.Content, "destroy = false") {
		t.Fatalf("preview: %+v", p)
	}
	for name, cid := range map[string]string{"other workspace": prod, "other project": b} {
		if w := s.do("POST", "/api/v1/contexts/"+cid+"/removals", removedStart(p)); w.Code != 409 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for _, root := range []string{s.roots["network"], s.roots["platform"], s.launch.Root()} {
		absent(t, filepath.Join(root, p.File))
	}
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/removals", strings.Replace(removedStart(p), `"acknowledgeWrite":true`, `"acknowledgeWrite":false`, 1)), 400, "acknowledgement_required")
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/removals", strings.Replace(removedStart(p), `"previewSha256":"`, `"previewSha256":"0`, 1)), 409, "preview_changed")
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/removals", strings.Replace(removedStart(p), `aws_s3_bucket.dev_logs`, `../x`, 1)), 409, "removed_blocked")
	absent(t, filepath.Join(s.roots["network"], p.File))

	if w := s.do("POST", "/api/v1/contexts/"+a+"/removals", removedStart(p)); w.Code != 201 {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	got, err := os.ReadFile(filepath.Join(s.roots["network"], p.File))
	if err != nil || string(got) != p.Content {
		t.Fatalf("written file differs from the preview: %q %v", got, err)
	}
	for _, root := range []string{s.roots["platform"], s.launch.Root()} {
		absent(t, filepath.Join(root, p.File))
	}
	if len(s.calls("plan")) != 0 || len(s.calls("apply")) != 0 {
		t.Fatal("writing the blocks ran the engine")
	}
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/removals", removedStart(p)), 409, "removed_blocked")
}
