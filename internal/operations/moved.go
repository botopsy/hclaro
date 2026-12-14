package operations

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"hclaro/internal/history"
	"hclaro/internal/imports"
	"hclaro/internal/safefile"
	"hclaro/internal/workspace"
)

// MovedWritten is the result of writing a moved-block file. Nothing was planned or applied.
type MovedWritten struct {
	Dir    string `json:"dir"`
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
}

// movedEnv is importEnv plus Git's ignore rules for the new file.
func (m *Manager) movedEnv() imports.Env {
	env := m.importEnv(m.store.Get())
	if m.Git != nil {
		env.Ignored = func(rel string) (bool, error) {
			ignored, err := m.Git.Ignored(m.base, m.root, rel)
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 128 {
				// Git says this is not a repository: no rule can ignore the file.
				return false, nil
			}
			return ignored, err
		}
	}
	return env
}

// PreviewMoved checks a request against the current configuration. It writes nothing and runs
// no engine command.
func (m *Manager) PreviewMoved(req imports.MovedRequest) imports.MovedPreview {
	p := imports.CheckMoved(m.movedEnv(), req)
	p.SHA256 = m.previewDigest2(p.SHA256)
	return p
}

// WriteMoved re-checks the request, verifies it still renders exactly what the user reviewed
// and writes the moved blocks to a new file. It plans nothing: the user starts the plan from
// the normal run dialog. Nothing is written when any check fails.
func (m *Manager) WriteMoved(req imports.MovedRequest, previewSHA256 string) (MovedWritten, error) {
	p, err := m.writeBlockFile("moved", "moved_blocked", "The moved blocks or their destination changed since you reviewed them. Review the preview again.", previewSHA256,
		func() blockPreview {
			p := imports.CheckMoved(m.movedEnv(), req)
			return blockPreview{p.Dir, p.File, p.Content, p.SHA256, p.Issues}
		},
		func(snap workspace.Snapshot, p blockPreview) history.Event {
			ev := history.Event{Kind: "moved-block-written", Moved: &history.MovedSummary{Dir: p.Dir, File: p.File, SHA256: p.SHA256}}
			for _, pair := range req.Pairs {
				ev.Moved.Pairs = append(ev.Moved.Pairs, history.MovedPair{From: pair.From, To: pair.To})
			}
			return ev
		})
	return MovedWritten{Dir: p.Dir, File: p.File, SHA256: p.SHA256}, err
}

// blockPreview is the part of a moved or removed preview a write needs.
type blockPreview struct {
	Dir, File, Content, SHA256 string
	Issues                     []imports.Issue
}

// writeBlockFile is the shared write of M36-01 and M36-02: re-check under the manager lock,
// require the reviewed digest, claim the root, revalidate a Hub scope, create one new file and
// record it. Nothing is planned or applied.
func (m *Manager) writeBlockFile(op, blockedCode, changedMsg, previewSHA256 string, check func() blockPreview, event func(workspace.Snapshot, blockPreview) history.Event) (blockPreview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return blockPreview{}, ErrClosed
	}
	if m.running != nil || m.starting {
		return blockPreview{}, ErrBusy
	}
	snap := m.store.Get()
	if snap.Status == "loading" {
		return blockPreview{}, ErrLoading
	}
	preview := check()
	for _, issue := range preview.Issues {
		if issue.Severity == "error" {
			return blockPreview{}, reject(blockedCode, issue.Message)
		}
	}
	if preview.SHA256 == "" || m.previewDigest2(preview.SHA256) != previewSHA256 {
		return blockPreview{}, reject("preview_changed", changedMsg)
	}
	release, ok := m.Locks.Acquire(m.root, op)
	if !ok {
		return blockPreview{}, ErrBusy
	}
	defer release()
	// A Hub workspace's scope is revalidated with the root claim held, before anything is written.
	if m.Verify != nil {
		m.starting = true
		m.mu.Unlock()
		d := m.Verify(m.base, op)
		m.mu.Lock()
		m.starting = false
		switch {
		case d != nil:
			return blockPreview{}, reject(d.Code, d.Message+" Nothing was written.")
		case m.closed:
			return blockPreview{}, ErrClosed
		}
	}
	rel := preview.File
	if preview.Dir != "." {
		rel = preview.Dir + "/" + preview.File
	}
	switch err := safefile.CreateAt(m.root, rel, []byte(preview.Content)); {
	case errors.Is(err, safefile.ErrFileExists):
		return blockPreview{}, reject("file_exists", fmt.Sprintf("%s already exists. Nothing was written.", preview.File))
	case err != nil:
		return blockPreview{}, reject("write_failed", fmt.Sprintf("%s could not be written safely.", preview.File))
	}
	if m.Recorder != nil {
		now := time.Now().UTC().Format(time.RFC3339)
		ev := event(snap, preview)
		ev.Status, ev.Final, ev.StartedAt, ev.FinishedAt, ev.Root = history.StatusSucceeded, true, now, now, m.root
		ev.Engine, ev.EngineVersion, ev.Workspace, ev.Command = snap.Info.Engine, snap.Info.Version, snap.Info.Workspace, []string{}
		m.Recorder.Record(ev)
	}
	return preview, nil
}

// previewDigest2 binds a moved preview digest like previewDigest binds an import's.
func (m *Manager) previewDigest2(sha string) string {
	return m.previewDigest(imports.Preview{SHA256: sha})
}
