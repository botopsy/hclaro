package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hclaro/internal/imports"
	"hclaro/internal/projects"
)

// Tests for the moved-block write (M36-01): a preview and a write belong to one Hub workspace,
// write one new file in its root and plan nothing.

const movedRequest = `{"pairs":[{"from":"aws_s3_bucket.legacy","to":"aws_s3_bucket.app_logs"}]}`

type scopedMovedPreview struct {
	imports.MovedPreview
	Scope projects.ScopeView `json:"scope"`
}

func (s *scopedServer) previewMoved(cid string) scopedMovedPreview {
	s.t.Helper()
	w := s.do("POST", "/api/v1/contexts/"+cid+"/moves/preview", movedRequest)
	if w.Code != 200 {
		s.t.Fatalf("moves preview: %d %s", w.Code, w.Body)
	}
	return decode[scopedMovedPreview](s.t, w)
}

func movedStart(p scopedMovedPreview) string {
	return `{"pairs":[{"from":"aws_s3_bucket.legacy","to":"aws_s3_bucket.app_logs"}],"previewSha256":"` + p.SHA256 + `","acknowledgeWrite":true}`
}

func TestScopedMovedWritesOnlyInItsRootAndPlansNothing(t *testing.T) {
	s := newScopedServer(t)
	a := s.openLoaded("network", "dev", "")
	prod := s.openLoaded("network", "prod", "")
	b := s.openLoaded("platform", "default", "")
	p := s.previewMoved(a)
	if p.Blocked || p.Scope.ContextID != a || !strings.Contains(p.Content, "from = aws_s3_bucket.legacy") {
		t.Fatalf("preview: %+v", p)
	}
	// Another workspace of the same project, or another project, cannot write this preview.
	for name, cid := range map[string]string{"other workspace": prod, "other project": b} {
		if w := s.do("POST", "/api/v1/contexts/"+cid+"/moves", movedStart(p)); w.Code != 409 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for _, root := range []string{s.roots["network"], s.roots["platform"], s.launch.Root()} {
		absent(t, filepath.Join(root, p.File))
	}
	// Both acknowledgements of the request body and the digest are checked.
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/moves", strings.Replace(movedStart(p), `"acknowledgeWrite":true`, `"acknowledgeWrite":false`, 1)), 400, "acknowledgement_required")
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/moves", strings.Replace(movedStart(p), `app_logs`, `other_logs`, 1)), 409, "preview_changed")
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/moves", strings.Replace(movedStart(p), `aws_s3_bucket.legacy`, `../x`, 1)), 409, "moved_blocked")
	absent(t, filepath.Join(s.roots["network"], p.File))

	w := s.do("POST", "/api/v1/contexts/"+a+"/moves", movedStart(p))
	if w.Code != 201 {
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
	// The file exists now: the same request is blocked and writes nothing more.
	if again := s.previewMoved(a); !again.Blocked {
		t.Fatalf("existing file not detected: %+v", again.Issues)
	}
	wantError(t, s.do("POST", "/api/v1/contexts/"+a+"/moves", movedStart(p)), 409, "moved_blocked")
}
