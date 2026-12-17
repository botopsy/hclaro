package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
)

// Exit codes of `hclaro ci`. Code 4 is reserved (M37-13).
const (
	ExitInternal    = 1
	ExitUsage       = 2
	ExitInvalidPlan = 3
)

// ExitError carries a specific process exit code; main returns Code for it.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// CIOptions are the flags of `hclaro ci`.
type CIOptions struct {
	Plan, Format, Output, Path, Engine string
}

// RunCI is the headless entry point; M37-02/04 replace it.
var RunCI = func(ctx context.Context, o CIOptions, stdout io.Writer) error {
	return &ExitError{Code: ExitInternal, Err: errors.New("ci: not implemented yet")}
}

// ParseCI parses the arguments after "ci". Problems are returned as exit-2 ExitErrors.
func ParseCI(args []string, output io.Writer) (CIOptions, error) {
	o := CIOptions{}
	flags := flag.NewFlagSet("hclaro ci", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&o.Plan, "plan", "", "Plan to summarize: the output of `show -json <planfile>`, or a saved binary plan (required)")
	flags.StringVar(&o.Format, "format", "markdown", "Report format: markdown, html or json")
	flags.StringVar(&o.Output, "output", "", "Write the report to this `file` (default: stdout)")
	flags.StringVar(&o.Path, "path", ".", "Project directory, used only for binary plans")
	flags.StringVar(&o.Engine, "engine", "", "Engine: terraform or tofu")
	flags.Usage = func() {
		fmt.Fprintln(output, "Usage: hclaro ci --plan <file> [flags]\n\nSummarize a plan without starting the UI. Nothing is applied.")
		flags.PrintDefaults()
		fmt.Fprintln(output, "\nExit codes: 0 success, 1 internal error, 2 invalid arguments, 3 invalid or unsupported plan.")
	}
	usage := func(msg string) (CIOptions, error) {
		return o, &ExitError{Code: ExitUsage, Err: errors.New(msg)}
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, err
		}
		return o, &ExitError{Code: ExitUsage, Err: err}
	}
	switch {
	case flags.NArg() > 0:
		return usage("ci: unexpected positional argument; use --plan")
	case o.Plan == "":
		return usage("ci: --plan is required")
	case o.Format != "markdown" && o.Format != "html" && o.Format != "json":
		return usage("ci: --format must be markdown, html or json")
	case o.Engine != "" && o.Engine != "terraform" && o.Engine != "tofu":
		return usage("ci: --engine must be terraform or tofu")
	}
	return o, nil
}
