package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"hclaro/internal/engine"
	"hclaro/internal/extplan"
	"hclaro/internal/state"
	"hclaro/internal/tfpolicy"
)

// binaryPlanMagic starts every saved binary plan (a zip archive).
var binaryPlanMagic = []byte("PK\x03\x04")

// binaryPlanHelp is the fixed text for every failure to read a binary plan. It never carries
// engine output or plan content.
const binaryPlanHelp = "the binary plan could not be converted: it must be read by the same engine and version that made it, from the initialized directory it was planned in (set --path and --engine), or pass the output of `show -json` instead"

// loadPlan reads --plan once (regular file, at most state.MaxBytes), converts a binary plan
// with `show -json` through the engine adapter, and returns the redacted review. The raw JSON
// stays in memory; no file is written.
func loadPlan(ctx context.Context, o CIOptions) (*extplan.Record, error) {
	fail := func(code int, format string, args ...any) error {
		return &ExitError{Code: code, Err: fmt.Errorf(format, args...)}
	}
	f, err := os.Open(o.Plan)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fail(ExitUsage, "ci: --plan: the file does not exist")
		}
		return nil, fail(ExitUsage, "ci: --plan: the file could not be opened")
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, fail(ExitUsage, "ci: --plan: not a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, state.MaxBytes+1))
	if err != nil {
		return nil, fail(ExitUsage, "ci: --plan: the file could not be read")
	}
	if len(raw) > state.MaxBytes {
		return nil, fail(ExitInvalidPlan, "ci: --plan: this file is larger than the %d MiB limit", state.MaxBytes>>20)
	}
	if bytes.HasPrefix(raw, binaryPlanMagic) {
		abs, err := filepath.Abs(o.Plan)
		if err != nil {
			return nil, fail(ExitUsage, "ci: --plan: the path could not be resolved")
		}
		if fi, err := os.Stat(o.Path); err != nil || !fi.IsDir() {
			return nil, fail(ExitUsage, "ci: --path: not a directory (it is used to read a binary plan)")
		}
		cli, err := engine.Detect(o.Path, o.Engine)
		if err != nil {
			return nil, fail(ExitInvalidPlan, "ci: %s", binaryPlanHelp)
		}
		raw, err = cli.ShowPlan(ctx, abs)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fail(ExitInternal, "ci: interrupted")
			}
			return nil, fail(ExitInvalidPlan, "ci: %s", binaryPlanHelp)
		}
	} else if !bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("{")) {
		return nil, fail(ExitInvalidPlan, "ci: --plan: not a plan; pass a saved binary plan or the output of `terraform show -json <planfile>` or `tofu show -json <planfile>`")
	}
	rec, err := extplan.Parse(raw)
	var refusal *extplan.RefusalError
	switch {
	case err == nil:
		return rec, nil
	case errors.As(err, &refusal):
		return nil, fail(ExitInvalidPlan, "ci: --plan: %s", refusalText(refusal))
	default:
		return nil, fail(ExitInternal, "ci: the plan could not be read")
	}
}

// refusalText is the CLI wording of an extplan refusal. The messages extplan writes for the
// browser tell the user to "Upload" a file, and some echo a version string taken from the plan
// file, which could carry terminal escape sequences into a CI log. So only the stable Code is
// used, and the text is fixed: nothing from the plan file is repeated.
func refusalText(r *extplan.RefusalError) string {
	const pass = "pass a saved binary plan or the output of `terraform show -json <planfile>` or `tofu show -json <planfile>`"
	switch r.Code {
	case "state_not_plan":
		return "this is a state document, not a plan; " + pass
	case "not_a_plan":
		return "not a plan; " + pass
	case "plan_too_large":
		return fmt.Sprintf("this file is larger than the %d MiB limit", state.MaxBytes>>20)
	case "unsupported_format":
		return "this plan format version is not supported; Hclaro reads format 1.x"
	case "unsupported_engine":
		return "this plan was made with an engine version Hclaro does not support; Hclaro supports " + tfpolicy.SupportText
	}
	return "not a supported plan; " + pass
}
