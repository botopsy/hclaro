// Package lockfile reads the locked provider versions from .terraform.lock.hcl. The parser is
// small, bounded and hand-written (no HCL dependency): it reads only version and constraints of
// each provider block and ignores hashes.
package lockfile

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	Name         = ".terraform.lock.hcl"
	MaxBytes     = 1 << 20
	MaxProviders = 500
)

// ErrUnreadable is the only failure: no detail leaks and no partial data is returned.
var ErrUnreadable = errors.New("lockfile could not be read")

// Provider is one locked provider, keyed by its source address in Read's result.
type Provider struct {
	Version     string `json:"version"`
	Constraints string `json:"constraints,omitempty"`
}

var (
	header = regexp.MustCompile(`^provider\s+"([^"\s]{1,200})"\s*\{\s*$`)
	// hashes may be open (`hashes = [`, entries follow) or complete on one line (`hashes = []`).
	hashesLine = regexp.MustCompile(`^hashes\s*=\s*\[(\s*("[^"]*"\s*,?\s*)*\])?$`)
	attr       = regexp.MustCompile(`^(version|constraints)\s*=\s*"([^"\\]{0,200})"\s*$`)
)

// Read parses the lockfile in root. A missing file returns (nil, nil). A symlink, a non-regular
// file, an oversized or malformed file returns ErrUnreadable.
func Read(root string) (map[string]Provider, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, ErrUnreadable
	}
	defer r.Close()
	info, err := r.Lstat(Name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxBytes {
		return nil, ErrUnreadable
	}
	f, err := r.Open(Name)
	if err != nil {
		return nil, ErrUnreadable
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil || len(data) > MaxBytes {
		return nil, ErrUnreadable
	}
	return Parse(data)
}

// Parse reads lockfile text. Terraform and OpenTofu both write one attribute per line, which is
// all this accepts; anything else outside comments and hashes is malformed.
// shortcut: no multi-line strings or one-line provider blocks, because init never writes them; upgrade to a real HCL parser if hand-edited lockfiles must work.
func Parse(data []byte) (map[string]Provider, error) {
	out := map[string]Provider{}
	var cur *Provider
	var source string
	inHashes := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//"):
		case inHashes:
			inHashes = line != "]"
		case cur == nil:
			m := header.FindStringSubmatch(line)
			if m == nil || len(out) >= MaxProviders {
				return nil, ErrUnreadable
			}
			if _, dup := out[m[1]]; dup {
				return nil, ErrUnreadable
			}
			source, cur = m[1], &Provider{}
		case line == "}":
			if cur.Version == "" {
				return nil, ErrUnreadable
			}
			out[source], cur = *cur, nil
		case hashesLine.MatchString(line):
			inHashes = strings.HasSuffix(line, "[")
		default:
			m := attr.FindStringSubmatch(line)
			if m == nil {
				return nil, ErrUnreadable
			}
			if m[1] == "version" {
				cur.Version = m[2]
			} else {
				cur.Constraints = m[2]
			}
		}
	}
	if sc.Err() != nil || cur != nil || inHashes {
		return nil, ErrUnreadable
	}
	return out, nil
}
