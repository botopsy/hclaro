package assist

import (
	"slices"
	"testing"
)

func TestEnvironIsCaseInsensitive(t *testing.T) {
	c := &CLI{}
	c.AuthEnv = []string{"ANTHROPIC_API_KEY"}
	got := c.Environ([]string{"Path=C:\\bin", "SystemRoot=C:\\Windows", "AWS_SECRET_ACCESS_KEY=x", "TERM=xterm"})
	for _, want := range []string{"Path=C:\\bin", "SystemRoot=C:\\Windows", "TERM=dumb"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q missing from %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("unexpected variables passed: %v", got)
	}
}
