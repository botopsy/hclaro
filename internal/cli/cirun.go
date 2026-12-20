package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"hclaro/internal/preflight"
	"hclaro/internal/report"
)

// RunCI is the headless `hclaro ci` entry point (M37-04): load the plan, render one report,
// write it to stdout or to a new file. It starts no server, opens no browser, reads no user
// configuration and makes no network call; nothing is planned, applied or written to state.
func RunCI(ctx context.Context, o CIOptions, stdout io.Writer) error {
	rec, err := loadPlan(ctx, o)
	if err != nil {
		return err
	}
	// A signal is absorbed by the caller's context, so honor it before writing anything.
	if ctx.Err() != nil {
		return &ExitError{Code: ExitInternal, Err: errors.New("ci: interrupted")}
	}
	rv := rec.Review
	impact := preflight.ImpactOf("plan", nil, rv.Changes, rv.Summary, rv.Imports)
	// Render fully before touching the file system, so a failure leaves nothing behind.
	var buf bytes.Buffer
	switch o.Format {
	case "html":
		err = report.HTML(&buf, rec, impact)
	case "json":
		err = report.JSON(&buf, rec, impact)
	default:
		err = report.Markdown(&buf, rec, impact)
	}
	if err != nil {
		return &ExitError{Code: ExitInternal, Err: errors.New("ci: the report could not be rendered")}
	}
	if o.Output == "" {
		if _, err := stdout.Write(buf.Bytes()); err != nil {
			return &ExitError{Code: ExitInternal, Err: errors.New("ci: the report could not be written")}
		}
	} else if err := writeReportFile(o.Output, buf.Bytes()); err != nil {
		return err
	}
	// The report is written first so a failing gate still leaves it for the PR comment.
	if o.Strict {
		return strictPolicy(o.Path, impact.DestructiveCount)
	}
	return nil
}

// strictPolicy is the only gate that needs nothing but the plan: of the preflight rules, git,
// label, account and context checks need facts a headless run does not have, so they are not
// evaluated here. An invalid policy file blocks, as in preflight. Messages are fixed text.
func strictPolicy(root string, destructive int) error {
	p, info := preflight.LoadPolicy(root)
	if !info.Valid {
		return &ExitError{Code: ExitPolicy, Err: errors.New("ci: --strict: " + preflight.PolicyFile + " is invalid: " + info.Error)}
	}
	if l := p.Rules.DestructiveLimit; l != nil && l.Severity == preflight.Block && destructive > l.Max {
		return &ExitError{Code: ExitPolicy, Err: fmt.Errorf("ci: --strict: the plan deletes, replaces or forgets %d object(s); the policy limit is %d", destructive, l.Max)}
	}
	return nil
}

// writeReportFile creates path as a new file (owner-only). It never replaces a file or follows
// a symbolic link at the final name, and refuses any path with a .git or .terraform directory
// among its resolved parents (the same rule as history exports). The report is written to a
// temporary file first and linked into place.
func writeReportFile(path string, b []byte) error {
	fail := func(msg string) error { return &ExitError{Code: ExitUsage, Err: errors.New("ci: --output: " + msg)} }
	if path == "" || strings.ContainsRune(path, 0) {
		return fail("the path is empty or invalid")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fail("the path cannot be resolved")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return fail("the directory does not exist")
	}
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		// EqualFold: .GIT is the same directory on case-insensitive file systems (macOS, Windows).
		if strings.EqualFold(part, ".terraform") || strings.EqualFold(part, ".git") {
			return fail("refusing to write into a .terraform or .git directory")
		}
	}
	target := filepath.Join(dir, filepath.Base(abs))
	tmp, err := os.CreateTemp(dir, ".hclaro-ci-*")
	if err != nil {
		return fail("the file could not be created")
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return &ExitError{Code: ExitInternal, Err: errors.New("ci: --output: the report could not be written")}
	}
	// Linking the finished file into place means a killed run never leaves a partial report
	// under the final name, and Link, like O_EXCL, fails on an existing file or any symlink.
	err = os.Link(tmp.Name(), target)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return fail("the file already exists; choose a new file name")
	}
	// shortcut: a file system without hard links gets a direct exclusive write, which can leave a partial file if killed; no cleanup beyond os.Remove on error.
	f, oerr := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if oerr != nil {
		if errors.Is(oerr, fs.ErrExist) {
			return fail("the file already exists; choose a new file name")
		}
		return fail("the file could not be created")
	}
	_, werr = f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(target)
		return &ExitError{Code: ExitInternal, Err: errors.New("ci: --output: the report could not be written")}
	}
	return nil
}
