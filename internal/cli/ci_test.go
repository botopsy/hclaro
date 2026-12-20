package cli

import (
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCI(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want CIOptions
		code int    // 0 = success
		msg  string // substring of the error
	}{
		{"defaults", []string{"--plan", "p.json"}, CIOptions{Plan: "p.json", Format: "markdown", Path: "."}, 0, ""},
		{"all flags", []string{"--plan", "p", "--format", "html", "--output", "o", "--path", "d", "--engine", "tofu"}, CIOptions{"p", "html", "o", "d", "tofu", false}, 0, ""},
		{"missing plan", nil, CIOptions{}, 2, "--plan is required"},
		{"bad format", []string{"--plan", "p", "--format", "pdf"}, CIOptions{}, 2, "--format must be"},
		{"bad engine", []string{"--plan", "p", "--engine", "pulumi"}, CIOptions{}, 2, "--engine must be"},
		{"positional", []string{"--plan", "p", "extra"}, CIOptions{}, 2, "unexpected positional"},
		{"unknown flag", []string{"--plan", "p", "--bogus"}, CIOptions{}, 2, "not defined"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, err := ParseCI(tc.args, io.Discard)
			if tc.code == 0 {
				if err != nil || o != tc.want {
					t.Fatalf("got %+v, %v", o, err)
				}
				return
			}
			var ee *ExitError
			if !errors.As(err, &ee) || ee.Code != tc.code || !strings.Contains(err.Error(), tc.msg) {
				t.Fatalf("got %v, want code %d containing %q", err, tc.code, tc.msg)
			}
		})
	}
}

func TestParseRoutesCIAndHelp(t *testing.T) {
	o, err := Parse([]string{"ci", "--plan", "p.json"}, io.Discard)
	if err != nil || o.CI == nil || o.CI.Plan != "p.json" {
		t.Fatalf("got %+v, %v", o, err)
	}
	var out strings.Builder
	if _, err := Parse([]string{"ci", "--help"}, &out); !errors.Is(err, flag.ErrHelp) || !strings.Contains(out.String(), "Usage: hclaro ci") {
		t.Fatalf("help: %v %q", err, out.String())
	}
}

func TestParseCIStrictNeedsExistingPath(t *testing.T) {
	_, err := ParseCI([]string{"--plan", "p", "--strict", "--path", filepath.Join(t.TempDir(), "typo")}, io.Discard)
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("want exit 2, got %v", err)
	}
}
