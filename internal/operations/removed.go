package operations

import (
	"hclaro/internal/history"
	"hclaro/internal/imports"
	"hclaro/internal/workspace"
)

// RemovedWritten is the result of writing a removed-block file. Nothing was planned or applied.
type RemovedWritten struct {
	Dir    string `json:"dir"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

func (m *Manager) removedEnv() imports.Env {
	env := m.movedEnv()
	env.SupportsRemoved = m.store.Get().Info.Capabilities.SupportsRemovedBlocks
	return env
}

// PreviewRemoved checks a request against the current snapshot and configuration. It writes
// nothing and runs no engine command.
func (m *Manager) PreviewRemoved(req imports.RemovedRequest) imports.RemovedPreview {
	p := imports.CheckRemoved(m.removedEnv(), req)
	p.SHA256 = m.previewDigest2(p.SHA256)
	return p
}

// WriteRemoved re-checks the request, verifies it still renders what the user reviewed and
// writes the removed blocks (destroy = false) to a new file. It plans nothing: the user starts
// the plan from the run dialog and reviews the forget actions there.
func (m *Manager) WriteRemoved(req imports.RemovedRequest, previewSHA256 string) (RemovedWritten, error) {
	p, err := m.writeBlockFile("removed", "removed_blocked", "The removed blocks, their destination or the state changed since you reviewed them. Review the preview again.", previewSHA256,
		func() blockPreview {
			p := imports.CheckRemoved(m.removedEnv(), req)
			return blockPreview{p.Dir, p.File, p.Content, p.SHA256, p.Issues}
		},
		func(_ workspace.Snapshot, p blockPreview) history.Event {
			return history.Event{Kind: "removed-block-written", Removed: &history.RemovedSummary{Dir: p.Dir, File: p.File, SHA256: p.SHA256, Addresses: req.Addresses}}
		})
	return RemovedWritten{Dir: p.Dir, File: p.File, SHA256: p.SHA256}, err
}
