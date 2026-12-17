package main

import (
	"errors"
	"fmt"
	"testing"

	"hclaro/internal/cli"
)

func TestExitCode(t *testing.T) {
	plain := errors.New("x")
	tests := []struct {
		err  error
		def  int
		want int
	}{
		{plain, 2, 2},
		{plain, 1, 1},
		{&cli.ExitError{Code: 3, Err: plain}, 1, 3},
		{fmt.Errorf("wrapped: %w", &cli.ExitError{Code: 2, Err: plain}), 1, 2},
	}
	for _, tc := range tests {
		if got := exitCode(tc.err, tc.def); got != tc.want {
			t.Errorf("exitCode(%v,%d)=%d want %d", tc.err, tc.def, got, tc.want)
		}
	}
}
