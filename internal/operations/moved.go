package operations

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"hclaro/internal/history"
	"hclaro/internal/imports"
	"hclaro/internal/safefile"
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return MovedWritten{}, ErrClosed
	}
	if m.running != nil || m.starting {
		return MovedWritten{}, ErrBusy
	}
	snap := m.store.Get()
	if snap.Status == "loading" {
		return MovedWritten{}, ErrLoading
	}
	preview := imports.CheckMoved(m.movedEnv(), req)
	for _, issue := range preview.Issues {
		if issue.Severity == "error" {
			return MovedWritten{}, reject("moved_blocked", issue.Message)
		}
	}
	if preview.SHA256 == "" || m.previewDigest2(preview.SHA256) != previewSHA256 {
		return MovedWritten{}, reject("preview_changed", "The moved blocks or their destination changed since you reviewed them. Review the preview again.")
	}
	release, ok := m.Locks.Acquire(m.root, "moved")
	if !ok {
		return MovedWritten{}, ErrBusy
	}
	defer release()
	// A Hub workspace's scope is revalidated with the root claim held, before anything is written.
	if m.Verify != nil {
		m.starting = true
		m.mu.Unlock()
		d := m.Verify(m.base, "moved")
		m.mu.Lock()
		m.starting = false
		switch {
		case d != nil:
			return MovedWritten{}, reject(d.Code, d.Message+" Nothing was written.")
		case m.closed:
			return MovedWritten{}, ErrClosed
		}
	}
	rel := preview.File
	if preview.Dir != "." {
		rel = preview.Dir + "/" + preview.File
	}
	switch err := safefile.CreateAt(m.root, rel, []byte(preview.Content)); {
	case errors.Is(err, safefile.ErrFileExists):
		return MovedWritten{}, reject("file_exists", fmt.Sprintf("%s already exists. Nothing was written.", preview.File))
	case err != nil:
		return MovedWritten{}, reject("write_failed", fmt.Sprintf("%s could not be written safely.", preview.File))
	}
	if m.Recorder != nil {
		now := time.Now().UTC().Format(time.RFC3339)
		ev := history.Event{Kind: "moved-block-written", Status: history.StatusSucceeded, Final: true, StartedAt: now, FinishedAt: now, Root: m.root,
			Engine: snap.Info.Engine, EngineVersion: snap.Info.Version, Workspace: snap.Info.Workspace, Command: []string{},
			Moved: &history.MovedSummary{Dir: preview.Dir, File: preview.File, SHA256: preview.SHA256}}
		for _, p := range req.Pairs {
			ev.Moved.Pairs = append(ev.Moved.Pairs, history.MovedPair{From: p.From, To: p.To})
		}
		m.Recorder.Record(ev)
	}
	return MovedWritten{Dir: preview.Dir, File: preview.File, SHA256: preview.SHA256}, nil
}

// previewDigest2 binds a moved preview digest like previewDigest binds an import's.
func (m *Manager) previewDigest2(sha string) string {
	return m.previewDigest(imports.Preview{SHA256: sha})
}
