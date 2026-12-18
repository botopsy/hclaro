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
		return nil
	}
	return writeReportFile(o.Output, buf.Bytes())
}

// writeReportFile creates path as a new file (owner-only). It never replaces a file or follows
// a symbolic link at the final name, and refuses a .git or .terraform directory. A failed write
// removes the partial file.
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
		if part == ".terraform" || part == ".git" {
			return fail("refusing to write into a .terraform or .git directory")
		}
	}
	target := filepath.Join(dir, filepath.Base(abs))
	// O_EXCL fails on an existing file and on a symbolic link, dangling or not.
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fail("the file already exists; choose a new file name")
		}
		return fail("the file could not be created")
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(target)
		return &ExitError{Code: ExitInternal, Err: fmt.Errorf("ci: --output: the report could not be written")}
	}
	return nil
}
