package imports

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// MovedPair is one suggested rename: the address that is deleted and the one that is created,
// both as the plan reports them (relative to the root module).
type MovedPair struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// MovedRequest asks for the moved blocks of the selected pairs. Hclaro chooses the folder and
// the file name; the user reviews both.
type MovedRequest struct {
	Pairs []MovedPair `json:"pairs"`
}

// MovedPreview is the side-effect-free result of checking a MovedRequest.
type MovedPreview struct {
	// Dir is the root-relative, slash-separated folder the file goes into ("." is the root).
	Dir     string  `json:"dir"`
	File    string  `json:"file"`
	Content string  `json:"content"`
	SHA256  string  `json:"sha256"`
	Issues  []Issue `json:"issues"`
	Blocked bool    `json:"blocked"`
}

const maxMovedPairs = 50

// CheckMoved validates a request without writing anything or running an engine.
func CheckMoved(env Env, req MovedRequest) (p MovedPreview) {
	p = MovedPreview{Dir: ".", Issues: []Issue{}}
	fail := func(code, message string) { p.Issues = append(p.Issues, Issue{code, "error", message}) }
	defer func() {
		for _, issue := range p.Issues {
			if issue.Severity == "error" {
				p.Blocked = true
			}
		}
	}()
	if len(req.Pairs) == 0 || len(req.Pairs) > maxMovedPairs {
		fail("invalid_pairs", fmt.Sprintf("Select between 1 and %d renames.", maxMovedPairs))
		return p
	}
	type resolved struct{ from, to, relFrom, relTo Address }
	var pairs []resolved
	var prefix []Step
	seen := map[string]bool{}
	for i, pair := range req.Pairs {
		from, errFrom := ParseAddress(pair.From)
		to, errTo := ParseAddress(pair.To)
		switch {
		case errFrom != nil || errTo != nil:
			fail("invalid_address", fmt.Sprintf("%q → %q: both must be managed resource instance addresses.", pair.From, pair.To))
			return p
		case from.Type != to.Type || from.String() == to.String():
			fail("invalid_pair", fmt.Sprintf("%s → %s: a moved block can only rename an object of one resource type to a different address.", from, to))
			return p
		case seen[from.String()] || seen[to.String()]:
			fail("duplicate_pair", fmt.Sprintf("%s or %s appears in more than one selected rename.", from, to))
			return p
		}
		seen[from.String()], seen[to.String()] = true, true
		common := commonModules(from.Modules, to.Modules)
		if i == 0 {
			prefix = common
		} else if !sameSteps(prefix, common) {
			fail("mixed_modules", "The selected renames belong in different module folders. Write them one module at a time.")
			return p
		}
		rel := func(a Address) Address { a.Modules = a.Modules[len(common):]; return a }
		pairs = append(pairs, resolved{from, to, rel(from), rel(to)})
	}

	var content strings.Builder
	content.WriteString("# Moved blocks prepared with Hclaro. Review them like any other configuration change.\n" +
		"# Keep them until every workspace of this configuration has applied the move.\n")
	var key strings.Builder
	for _, r := range pairs {
		content.WriteString("\n" + MovedBlock(r.relFrom, r.relTo))
		key.WriteString(r.from.String() + "\x00" + r.to.String() + "\x00")
	}
	sum := sha256.Sum256([]byte(key.String()))
	p.File = "hclaro_moved_" + hex.EncodeToString(sum[:4]) + ".tf"
	p.Content = content.String()

	realRoot, rootErr := filepath.EvalSymlinks(env.Root)
	dir, err := realRoot, rootErr
	if len(prefix) > 0 {
		dir, err = moduleDir(env, Address{Modules: prefix})
	}
	if err != nil || rootErr != nil || !within(realRoot, dir) {
		fail("folder_unresolved", "The folder of the module that must hold these blocks could not be found inside this project, so Hclaro will not write there. Add the moved blocks yourself.")
		return p
	}
	rel, _ := filepath.Rel(realRoot, dir)
	p.Dir = filepath.ToSlash(rel)
	where := p.Dir + "/" + p.File
	if p.Dir == "." {
		where = p.File
	}
	if exists(dir, p.File) {
		fail("file_exists", fmt.Sprintf("%s already exists. Hclaro never overwrites or appends to existing files.", where))
	}
	if env.Ignored != nil {
		if ignored, err := env.Ignored(where); err != nil || ignored {
			fail("folder_ignored", "Git ignores this file name or its folder (or could not tell), and a file Git ignores is not part of the project.")
		}
	}
	existing, err := movedBlocks(dir)
	if err != nil {
		fail("config_unreadable", "A configuration file in that folder could not be read or decoded, so Hclaro cannot rule out an existing moved block. Check file permissions and syntax first.")
		return p
	}
	for _, r := range pairs {
		if file := existing[r.relFrom.String()]; file != "" {
			fail("moved_exists", fmt.Sprintf("%s already has a moved block with from = %s. Review that block instead of adding another.", file, r.relFrom))
		}
		if file := existing[r.relTo.String()]; file != "" {
			fail("moved_exists", fmt.Sprintf("%s already has a moved block with to = %s. Review that block instead of adding another.", file, r.relTo))
		}
		// A block for a resource that is still declared under its old name would conflict. A
		// new index on the same resource (x to x[0]) keeps the declaration and is fine.
		if r.from.Resource() == r.to.Resource() && len(r.from.Modules) == len(r.to.Modules) && sameSteps(r.from.Modules, r.to.Modules) {
			continue
		}
		fromDir, err := moduleDir(env, r.from)
		if err != nil {
			fail("config_unverified", fmt.Sprintf("The module folder of %s was not found, so Hclaro cannot confirm its resource block is gone.", r.from))
			continue
		}
		switch found, err := findResource(fromDir, r.from); {
		case err != nil:
			fail("config_unreadable", fmt.Sprintf("The configuration holding %s could not be read completely.", r.from.Resource()))
		case found != nil:
			fail("from_in_config", fmt.Sprintf("%s still exists in %s. A moved block needs the old address to be gone from the configuration; remove the old resource block first.", r.from.Resource(), found.file))
		}
	}
	p.SHA256 = Digest(where, "", p.Content)
	return p
}

func commonModules(a, b []Step) []Step {
	n := 0
	for n < len(a) && n < len(b) && a[n].Name == b[n].Name && a[n].Key.String() == b[n].Key.String() {
		n++
	}
	return a[:n]
}

func sameSteps(a, b []Step) bool {
	return len(a) == len(b) && len(commonModules(a, b)) == len(a)
}

var (
	movedBlockRe = regexp.MustCompile(`(?s)\bmoved[ \t]*\{(.*?)\}`)
	fromLine     = regexp.MustCompile(`(?m)^[ \t]*from[ \t]*=[ \t]*([^\s#]+)`)
)

// movedBlocks maps every from and to address of the moved blocks in dir to the file that holds
// it. A file that cannot be read or decoded is an error: it may hold such a block.
func movedBlocks(dir string) (map[string]string, error) {
	names, err := configFiles(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, name := range names {
		b, err := readBounded(filepath.Join(dir, name), maxConfigFile)
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(name, ".json") {
			var doc struct {
				Moved json.RawMessage `json:"moved"`
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				return nil, err
			}
			if doc.Moved == nil {
				continue
			}
			bodies, err := jsonBlocks(doc.Moved)
			if err != nil {
				return nil, err
			}
			for _, body := range bodies {
				for _, k := range []string{"from", "to"} {
					var v string
					if json.Unmarshal(body[k], &v) == nil && v != "" {
						out[strings.TrimSpace(v)] = name
					}
				}
			}
			continue
		}
		for _, m := range movedBlockRe.FindAllSubmatch(b, -1) {
			for _, re := range []*regexp.Regexp{fromLine, targetLine} {
				for _, l := range re.FindAllSubmatch(m[1], -1) {
					out[string(l[1])] = name
				}
			}
		}
	}
	return out, nil
}
