//go:build realengine

package qualify

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// M36-02: stop managing a resource through Hclaro's removed-block flow, once per engine.
// The user step (deleting the resource block) is a file edit by the harness; Hclaro writes
// the block, plans and applies it through the reviewed-plan path.
func TestRealRemovedBlock(t *testing.T) {
	if run == nil {
		t.Skip(runSkip)
	}
	for _, name := range engines() {
		run.Scenario(t, "m3602-removed-block-"+name, name, "launch", false, func(s *Scenario) {
			vars := []string{"launch.tfvars"}
			project, dirs, env, h := launch(s, name, "removed", "main.tf", "out/keep.txt")
			first := s.LaunchPlan(h, project, name, vars)
			if _, op := s.ApplyReviewed(h, first.ID); op.Outcome != "applied" {
				s.Fatalf("setup apply ended %s, outcome %q", op.Status, op.Outcome)
			}
			keep := filepath.Join(project, "out", "keep.txt")
			if _, err := os.Stat(keep); err != nil {
				s.Fatalf("setup: %v", err)
			}
			req := map[string]any{"addresses": []string{"local_file.keep"}}
			var p struct {
				File    string `json:"file"`
				Content string `json:"content"`
				SHA256  string `json:"sha256"`
				Blocked bool   `json:"blocked"`
				Issues  []struct {
					Code string `json:"code"`
				} `json:"issues"`
			}
			preview := func() {
				if r, err := h.client.Do("POST", "removals/preview", req, &p); err != nil || r.Status != 200 {
					s.Fatalf("removals preview: %v %d %s", err, r.Status, r.Code)
				}
			}
			// The resource block is still declared: the write must be blocked.
			preview()
			if !p.Blocked {
				s.Fatalf("preview not blocked while local_file.keep is still declared: %+v", p.Issues)
			}
			// The user's step: delete the declaration.
			main := filepath.Join(project, "main.tf")
			b, _ := os.ReadFile(main)
			cut := strings.Index(string(b), `resource "local_file" "keep"`)
			if cut < 0 || os.WriteFile(main, b[:cut], 0o600) != nil {
				s.Fatalf("could not delete the local_file.keep block")
			}
			preview()
			if p.Blocked || !strings.Contains(p.Content, "destroy = false") || strings.Contains(p.Content, "destroy = true") {
				s.Fatalf("preview after deleting the block: blocked %v %+v\n%s", p.Blocked, p.Issues, p.Content)
			}
			s.allowed[filepath.Join(project, p.File)] = true
			body := map[string]any{"addresses": req["addresses"], "previewSha256": p.SHA256, "acknowledgeWrite": true}
			if r, err := h.client.Do("POST", "removals", body, nil); err != nil || r.Status != 201 {
				s.Fatalf("removals write: %v %d %s", err, r.Status, r.Code)
			}
			if got, err := os.ReadFile(filepath.Join(project, p.File)); err != nil || string(got) != p.Content {
				s.Fatalf("written file differs from the preview: %q %v", got, err)
			}
			detail := s.LaunchPlan(h, project, name, vars)
			s.Observe("plan after the removed block: %s", detail)
			if got := planned(detail, "forget"); !slices.Equal(got, []string{"local_file.keep"}) {
				s.Fatalf("forget changes %v, want [local_file.keep]", got)
			}
			if d := planned(detail, "delete"); len(d) != 0 {
				s.Fatalf("plan deletes %v", d)
			}
			if _, op := s.ApplyReviewed(h, detail.ID); op.Status != "succeeded" || op.Outcome != "applied" {
				s.Fatalf("apply ended %s, outcome %q", op.Status, op.Outcome)
			}
			if _, err := os.Stat(keep); err != nil {
				s.Fatalf("out/keep.txt is gone after the forget: %v", err)
			}
			if st := s.ShowState(dirs, env, name, project, ""); st["local_file.keep"].Address != "" || st["terraform_data.other"].Address == "" {
				s.Fatalf("state after the forget: %v", addresses(st))
			}
		})
	}
}
