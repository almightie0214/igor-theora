package gate

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

const Filename = "theora.gate.json"

type Definition struct {
	Prepare []string `json:"prepare"`
	Checks  []Check  `json:"checks"`
}

// Check runs on every candidate when Paths is empty. Otherwise it runs only
// when a changed file is at or below one of its repository-relative paths.
type Check struct {
	Run   string   `json:"run"`
	Paths []string `json:"paths,omitempty"`
}

func ParseDefinition(name string, data []byte) (Definition, error) {
	d := Definition{Prepare: []string{}}
	if err := fileio.DecodeJSON(name, data, &d, true); err != nil {
		return d, err
	}
	if d.Prepare == nil {
		return d, lang.Errorf("%s: prepare must be an array", name)
	}
	// The gate's top-level keys are case-sensitive. Go matches struct tags folded.
	for key := range fileio.JSONMemberOffsets(data) {
		if key != "checks" && key != "prepare" {
			return d, lang.Errorf("%s: unknown gate field %q", name, key)
		}
		if key == "checks" && d.Checks == nil {
			return d, lang.Errorf("%s: checks must be an array", name)
		}
	}
	for i := range d.Checks {
		for j, p := range d.Checks[i].Paths {
			if p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"); p != "" {
				p = path.Clean(p)
			}
			d.Checks[i].Paths[j] = p
		}
	}
	if err := d.validate(); err != nil {
		return d, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

func (d Definition) validate() error {
	if len(d.Checks) == 0 {
		return lang.Errorf("gate requires at least one check")
	}
	for _, cmd := range d.Commands() {
		if strings.TrimSpace(cmd) == "" {
			return lang.Errorf("empty gate command")
		}
	}
	for _, c := range d.Checks {
		for _, p := range c.Paths {
			if p == "" || p == ".." || strings.HasPrefix(p, "../") || path.IsAbs(p) || strings.Contains(p, ":") {
				return lang.Errorf("check path %q must be relative to the repository root", p)
			}
		}
	}
	return nil
}

// Commands lists the commands that prepare and then those that check.
func (d Definition) Commands() []string {
	commands := slices.Clone(d.Prepare)
	for _, c := range d.Checks {
		commands = append(commands, c.Run)
	}
	return commands
}

// plan keeps the checks without paths and those covering a changed file,
// under either name of a rename. The rest are skipped.
func (d Definition) plan(changes []snapshot.Change) (run []CheckResult, skipped []string) {
	run = d.preparePlan()
	for _, c := range d.Checks {
		if len(c.Paths) == 0 || slices.ContainsFunc(changes, func(ch snapshot.Change) bool {
			return c.covers(ch.Path) || (ch.OldPath != "" && c.covers(ch.OldPath))
		}) {
			run = append(run, CheckResult{Stage: "checks", Command: c.Run})
		} else {
			skipped = append(skipped, c.Run)
		}
	}
	return run, skipped
}

func (d Definition) preparePlan() (run []CheckResult) {
	for _, cmd := range d.Prepare {
		run = append(run, CheckResult{Stage: "prepare", Command: cmd})
	}
	return run
}

// covers matches whole path segments. Git paths are compared case-insensitively
// because a definition written on Windows may differ in case from the tree.
func (c Check) covers(name string) bool {
	name = strings.ToLower(name)
	for _, p := range c.Paths {
		p = strings.ToLower(p)
		if p == "." || name == p || strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

func (d Definition) scoped(name string) bool {
	return slices.ContainsFunc(d.Checks, func(c Check) bool { return c.covers(name) })
}
