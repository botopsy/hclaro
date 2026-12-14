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

// RemovedRequest asks for removed blocks (destroy = false) for the selected addresses: managed
// resource instances, or whole module calls such as module.network. Hclaro chooses the folder
// and file name; the user reviews both.
type RemovedRequest struct {
	Addresses []string `json:"addresses"`
	// AcknowledgeInstances confirms that a block covers every instance of its resource.
	AcknowledgeInstances bool `json:"acknowledgeInstances"`
}

// RemovedTarget is one block of the preview: the resource or module it names and how many
// state instances it forgets.
type RemovedTarget struct {
	From      string `json:"from"`
	Instances int    `json:"instances"`
	Selected  int    `json:"selected"`
}

// RemovedPreview is the side-effect-free result of checking a RemovedRequest.
type RemovedPreview struct {
	Dir     string          `json:"dir"`
	File    string          `json:"file"`
	Content string          `json:"content"`
	SHA256  string          `json:"sha256"`
	Targets []RemovedTarget `json:"targets"`
	// NeedsAck is true when a block covers instances that were not selected.
	NeedsAck bool    `json:"needsAck"`
	Issues   []Issue `json:"issues"`
	Blocked  bool    `json:"blocked"`
}

const maxRemoved = 50

// RemovedBlock renders one removed block exactly as it is written to disk. An instance key is
// dropped (the block covers the whole resource), and so are module keys. The destroy = false
// line is fixed: Hclaro never writes destroy = true.
func RemovedBlock(from Address) string {
	parts := []string{}
	for _, m := range from.Modules {
		parts = append(parts, "module."+m.Name)
	}
	if from.Type != "" {
		parts = append(parts, from.Resource())
	}
	return "removed {\n  from = " + strings.Join(parts, ".") + "\n\n  lifecycle {\n    destroy = false\n  }\n}\n"
}

// parseRemovedTarget accepts a resource instance address or an unkeyed module call address.
func parseRemovedTarget(text string) (Address, error) {
	if a, err := ParseAddress(text); err == nil {
		return a, nil
	}
	var a Address
	rest := text
	for strings.HasPrefix(rest, "module.") && len(a.Modules) < 32 {
		name := identifier.FindString(rest[len("module."):])
		if name == "" {
			return a, ErrAddress
		}
		a.Modules = append(a.Modules, Step{Name: name})
		rest = rest[len("module.")+len(name):]
		if rest == "" {
			return a, nil
		}
		if !strings.HasPrefix(rest, ".") {
			return a, ErrAddress
		}
		rest = rest[1:]
	}
	return a, ErrAddress
}

func sameModuleNames(a, b []Step) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name {
			return false
		}
	}
	return true
}

// CheckRemoved validates a request without writing anything or running an engine.
func CheckRemoved(env Env, req RemovedRequest) (p RemovedPreview) {
	p = RemovedPreview{Dir: ".", Targets: []RemovedTarget{}, Issues: []Issue{}}
	fail := func(code, message string) { p.Issues = append(p.Issues, Issue{code, "error", message}) }
	defer func() {
		for _, issue := range p.Issues {
			if issue.Severity == "error" {
				p.Blocked = true
			}
		}
	}()
	if !env.SupportsRemoved {
		fail("engine_unsupported", "Needs Terraform 1.7 or OpenTofu 1.7 or later.")
		return p
	}
	if len(req.Addresses) == 0 || len(req.Addresses) > maxRemoved {
		fail("invalid_addresses", fmt.Sprintf("Select between 1 and %d managed instances or modules.", maxRemoved))
		return p
	}
	if env.Snapshot != "ready" {
		fail("state_unverified", "The state snapshot is not readable, so Hclaro cannot tell what these blocks would forget. Resolve the workspace error first.")
		return p
	}
	type target struct {
		full, rel Address // rel is relative to the folder that holds the block
		container []Step  // the modules that declare it; their folder holds the declaration
		selected  int
	}
	var targets []*target
	byFrom := map[string]*target{}
	var prefix []Step
	for i, text := range req.Addresses {
		a, err := parseRemovedTarget(text)
		if err != nil {
			fail("invalid_address", fmt.Sprintf("%q is not a managed resource instance or a module call. Data sources cannot be selected.", text))
			return p
		}
		full := a
		full.Key = nil
		container := a.Modules
		if a.Type == "" {
			container = a.Modules[:len(a.Modules)-1]
		}
		if i == 0 {
			prefix = container
		} else if !sameSteps(prefix, container) {
			fail("mixed_modules", "The selected items belong in different module folders. Write them one module at a time.")
			return p
		}
		rel := full
		rel.Modules = full.Modules[len(prefix):]
		// Module keys are dropped from the block, so two keyed instances share one target.
		for j := range full.Modules {
			full.Modules[j].Key = nil
		}
		t := byFrom[full.String()]
		if t == nil {
			t = &target{full: full, rel: rel, container: container}
			byFrom[full.String()] = t
			targets = append(targets, t)
		}
		t.selected++
	}

	var content strings.Builder
	content.WriteString("# Removed blocks prepared with Hclaro. Review them like any other configuration change.\n" +
		"# destroy = false makes the engine forget the object and leave it in place. The blocks have no\n" +
		"# further effect once every workspace of this configuration has applied them; remove them then.\n")
	var key strings.Builder
	for _, t := range targets {
		n := 0
		for _, r := range env.Index.Resources {
			if r.Mode != "managed" {
				continue
			}
			ra, err := ParseAddress(r.Address)
			if err != nil {
				continue
			}
			switch {
			case t.full.Type == "" && len(ra.Modules) >= len(t.full.Modules) && sameModuleNames(ra.Modules[:len(t.full.Modules)], t.full.Modules):
				n++
			case t.full.Type != "" && ra.Resource() == t.full.Resource() && sameModuleNames(ra.Modules, t.full.Modules):
				n++
			}
		}
		if n == 0 {
			fail("not_in_state", fmt.Sprintf("%s has no instances in state, so there is nothing to stop managing.", t.full))
		}
		if t.full.Type != "" && n > t.selected {
			p.NeedsAck = true
		}
		p.Targets = append(p.Targets, RemovedTarget{From: t.full.String(), Instances: n, Selected: t.selected})
		content.WriteString("\n" + RemovedBlock(t.rel))
		key.WriteString(t.full.String() + "\x00")
	}
	if p.NeedsAck && !req.AcknowledgeInstances {
		fail("instances_unacknowledged", "A removed block covers every instance of its resource, not only the ones selected. Confirm that all of them will be forgotten.")
	}
	sum := sha256.Sum256([]byte(key.String()))
	p.File = "hclaro_removed_" + hex.EncodeToString(sum[:4]) + ".tf"
	p.Content = content.String()

	realRoot, rootErr := filepath.EvalSymlinks(env.Root)
	dir, err := realRoot, rootErr
	if len(prefix) > 0 {
		dir, err = moduleDir(env, Address{Modules: prefix})
	}
	if err != nil || rootErr != nil || !within(realRoot, dir) {
		fail("folder_unresolved", "The folder of the module that must hold these blocks could not be found inside this project, so Hclaro will not write there. Add the removed blocks yourself.")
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
	existing, err := blockAddresses(dir)
	if err != nil {
		fail("config_unreadable", "A configuration file in that folder could not be read or decoded, so Hclaro cannot rule out an existing block. Check file permissions and syntax first.")
		return p
	}
	for _, t := range targets {
		for _, a := range []string{t.rel.String(), t.full.String()} {
			if file := existing[a]; file != "" {
				fail("block_exists", fmt.Sprintf("%s already has a removed, moved or import block for %s. Review that block instead of adding another.", file, a))
				break
			}
		}
		// The block is only valid once the declaration is gone from configuration.
		fromDir, err := moduleDir(env, Address{Modules: t.container})
		if err != nil {
			fail("config_unverified", fmt.Sprintf("The module folder of %s was not found, so Hclaro cannot confirm it is gone from configuration.", t.full))
			continue
		}
		var found string
		if t.full.Type == "" {
			found, err = findModuleCall(fromDir, t.full.Modules[len(t.full.Modules)-1].Name)
		} else if b, e := findResource(fromDir, t.full); e != nil {
			err = e
		} else if b != nil {
			found = b.file
			if b.line > 0 {
				found = fmt.Sprintf("%s (line %d)", b.file, b.line)
			}
		}
		switch {
		case err != nil:
			fail("config_unreadable", fmt.Sprintf("The configuration holding %s could not be read completely.", t.full))
		case found != "":
			fail("from_in_config", fmt.Sprintf("%s is still declared in %s. Delete or comment out that block first, then check again: a removed block needs the declaration gone.", t.full, found))
		}
	}
	p.SHA256 = Digest(where, "", p.Content)
	return p
}

var (
	fromTargetLine = regexp.MustCompile(`(?m)^[ \t]*(?:from|to)[ \t]*=[ \t]*([^\s#]+)`)
	moduleHeader   = `(?m)^[ \t]*module[ \t]+"?%s"?[ \t]*\{`
)

// blockAddresses maps every address named by a from or to line of a configuration file in dir
// (removed, moved and import blocks) to that file. It over-approximates on purpose: any such
// line counts, in any block. A file that cannot be read or decoded is an error.
func blockAddresses(dir string) (map[string]string, error) {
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
		if !strings.HasSuffix(name, ".json") {
			for _, m := range fromTargetLine.FindAllSubmatch(b, -1) {
				out[string(m[1])] = name
			}
			continue
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
		for _, kind := range []string{"removed", "moved", "import"} {
			if doc[kind] == nil {
				continue
			}
			bodies, err := jsonBlocks(doc[kind])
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
		}
	}
	return out, nil
}

// findModuleCall returns the file that declares module "name" in dir, or "".
func findModuleCall(dir, name string) (string, error) {
	names, err := configFiles(dir)
	if err != nil {
		return "", err
	}
	header := regexp.MustCompile(fmt.Sprintf(moduleHeader, regexp.QuoteMeta(name)))
	for _, n := range names {
		b, err := readBounded(filepath.Join(dir, n), maxConfigFile)
		if err != nil {
			return "", err
		}
		if strings.HasSuffix(n, ".json") {
			var doc struct {
				Module map[string]json.RawMessage `json:"module"`
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				return "", err
			}
			if _, ok := doc.Module[name]; ok {
				return n, nil
			}
		} else if header.Match(b) {
			return n, nil
		}
	}
	return "", nil
}
