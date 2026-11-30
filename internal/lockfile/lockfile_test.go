package lockfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `# This file is maintained automatically by "terraform init".
// Manual edits may be lost.

provider "registry.terraform.io/hashicorp/aws" {
  version     = "5.31.0"
  constraints = "~> 5.0"
  hashes = [
    "h1:abc=",
    "zh:def", # trailing
  ]
}

provider "registry.opentofu.org/hashicorp/random" {
  version = "3.6.0"
  hashes = [
    "h1:xyz=",
  ]
}
`

func TestParse(t *testing.T) {
	got, err := Parse([]byte(sample))
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if p := got["registry.terraform.io/hashicorp/aws"]; p.Version != "5.31.0" || p.Constraints != "~> 5.0" {
		t.Fatalf("aws = %+v", p)
	}
	if p := got["registry.opentofu.org/hashicorp/random"]; p.Version != "3.6.0" || p.Constraints != "" {
		t.Fatalf("random = %+v", p)
	}
}

func TestParseOneLineHashes(t *testing.T) {
	got, err := Parse([]byte("provider \"a/b/c\" {\n  version = \"1.0.0-rc1\"\n  hashes = [\"h1:x=\", \"zh:y\"]\n}\nprovider \"a/b/d\" {\n  version = \"2.0.0\"\n  hashes = []\n}\n"))
	if err != nil || got["a/b/c"].Version != "1.0.0-rc1" || got["a/b/d"].Version != "2.0.0" {
		t.Fatalf("%v, %v", got, err)
	}
}

func TestParseMalformed(t *testing.T) {
	for name, in := range map[string]string{
		"unclosed":    "provider \"a/b/c\" {\n  version = \"1.0.0\"\n",
		"no version":  "provider \"a/b/c\" {\n  constraints = \"1\"\n}\n",
		"junk":        "provider \"a/b/c\" {\n  version = \"1.0.0\"\n  evil = \"x\"\n}\n",
		"outside":     "version = \"1.0.0\"\n",
		"duplicate":   "provider \"a/b/c\" {\n version = \"1.0.0\"\n}\nprovider \"a/b/c\" {\n version = \"1.0.1\"\n}\n",
		"open hashes": "provider \"a/b/c\" {\n version = \"1.0.0\"\n hashes = [\n \"h1:x\",\n}\n",
	} {
		if got, err := Parse([]byte(in)); err != ErrUnreadable || got != nil {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	var b strings.Builder
	for i := 0; i <= MaxProviders; i++ {
		b.WriteString("provider \"a/b/p" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676)) + "\" {\n version = \"1.0.0\"\n}\n")
	}
	if _, err := Parse([]byte(b.String())); err != ErrUnreadable {
		t.Errorf("too many providers: %v", err)
	}
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	if got, err := Read(dir); got != nil || err != nil {
		t.Fatalf("missing: %v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, Name), []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(dir); err != nil || len(got) != 2 {
		t.Fatalf("ok: %v, %v", got, err)
	}
	// Oversized.
	big := t.TempDir()
	os.WriteFile(filepath.Join(big, Name), []byte(strings.Repeat("#\n", MaxBytes)), 0o600)
	if got, err := Read(big); got != nil || err != ErrUnreadable {
		t.Fatalf("big: %v, %v", got, err)
	}
	// Symlink, even to a valid file.
	link := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, Name), filepath.Join(link, Name)); err != nil {
		t.Skip("symlinks unavailable")
	}
	if got, err := Read(link); got != nil || err != ErrUnreadable {
		t.Fatalf("symlink: %v, %v", got, err)
	}
	// A directory.
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, Name), 0o700)
	if _, err := Read(d); err != ErrUnreadable {
		t.Fatalf("dir: %v", err)
	}
}
