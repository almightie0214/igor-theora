package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
)

// Not persisted: only this process can attest to the environment of both candidate checks.
type priorGate struct {
	runID           int64
	base, candidate string
	report          gate.Report
	root            string
	commands        [][]string
	defaultsKnown   bool
}

type gateSkipRecord struct {
	GateRun  int64    `json:"gate_run"`
	Packages []string `json:"packages"`
	Diff     string   `json:"diff"`
}

func (prior *priorGate) matches(root, base string, commands [][]string) bool {
	return prior != nil && prior.defaultsKnown && goDefaultsKnown(gate.Options{}) && prior.root == root && prior.base == base && slices.EqualFunc(prior.commands, commands, slices.Equal[[]string])
}

func candidateGateCheck(tree string, merged bool, compared []string) bool {
	return !merged && len(compared) == 0 && filepath.Base(tree) != "integration"
}

func gateSkipPlan(prior priorGate, base, module string, files []string) (incremental bool, packages []string) {
	if prior.base != base || module == "" {
		return false, nil
	}
	command, complete := gateSkipInput(prior, base, files)
	if !complete {
		return false, nil
	}
	passed := passedGatePackages(command, module)
	for _, pkg := range prior.report.Affected {
		if !passed[pkg] {
			packages = append(packages, pkg)
		}
	}
	sort.Strings(packages)
	return true, packages
}

func gateSkipInput(prior priorGate, base string, files []string) (gate.CommandResult, bool) {
	if prior.base != base {
		return gate.CommandResult{}, false
	}
	for _, file := range files {
		if !strings.HasSuffix(file, ".go") {
			return gate.CommandResult{}, false
		}
	}
	return lastCompleteGoTest(prior.report)
}

// A report stops at the first failed command, so only one affected command that is the sole go test can narrow selection.
func gateSkipDefinition(commands [][]string) bool {
	tests, affected := 0, 0
	testUsesAffected := false
	for _, argv := range commands {
		isTest := len(argv) >= 2 && argv[0] == "go" && argv[1] == "test"
		if isTest {
			tests++
		}
		for _, arg := range argv {
			if arg == "{affected}" {
				affected++
				testUsesAffected = isTest
			}
		}
	}
	return tests == 1 && affected == 1 && testUsesAffected
}

func lastCompleteGoTest(report gate.Report) (gate.CommandResult, bool) {
	for i := len(report.Commands) - 1; i >= 0; i-- {
		command := report.Commands[i]
		if len(command.Argv) < 2 || command.Argv[0] != "go" || command.Argv[1] != "test" {
			continue
		}
		if command.Skipped != "" || command.StdoutTruncated || command.StderrTruncated {
			return command, false
		}
		text := string(command.Stdout) + "\n" + string(command.Stderr)
		for _, marker := range []string{"[build failed]", "[setup failed]", "panic:", "test timed out"} {
			if strings.Contains(text, marker) {
				return command, false
			}
		}
		return command, true
	}
	return gate.CommandResult{}, false
}

func passedGatePackages(command gate.CommandResult, module string) map[string]bool {
	format := regexp.MustCompile(`^ok\s+([^\s]+)\s+[0-9.]+s(?:\s|$)`)
	passed := make(map[string]bool)
	for _, line := range strings.Split(string(command.Stdout)+"\n"+string(command.Stderr), "\n") {
		parts := format.FindStringSubmatch(line)
		if parts == nil {
			continue
		}
		pkg := parts[1]
		if pkg == module {
			passed["./."] = true
			passed["."] = true
		} else if strings.HasPrefix(pkg, module+"/") {
			dir := strings.TrimPrefix(pkg, module+"/")
			if gatePath(dir) {
				passed["./"+dir] = true
			}
		}
	}
	return passed
}

// Saved defaults are independent of the environment, so the earlier gate report can be reused only when their absence is confirmed.
func goDefaultsKnown(opts gate.Options) bool {
	for _, entry := range gate.Environment(opts.Env) {
		name, value, _ := strings.Cut(entry, "=")
		if name == "GOFLAGS" && strings.TrimSpace(value) != "" && strings.TrimSpace(value) != "-trimpath" {
			return false
		}
		if (name == "HOME" || name == "APPDATA" || name == "XDG_CONFIG_HOME") && value != os.Getenv(name) {
			return false
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(dir) {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "go", "env"))
	return os.IsNotExist(err)
}

// Only packages actually omitted by selection belong in the audit record.
func gateSkipped(record *gateSkipRecord, report gate.Report) *gateSkipRecord {
	if record == nil || report.Affected == nil {
		return nil
	}
	selected := make(map[string]bool)
	for _, pkg := range report.Affected {
		if pkg == "./..." {
			return nil
		}
		selected[pkg] = true
	}
	var skipped []string
	for _, pkg := range record.Packages {
		if !selected[pkg] {
			skipped = append(skipped, pkg)
		}
	}
	if len(skipped) == 0 {
		return nil
	}
	sort.Strings(skipped)
	record.Packages = skipped
	return record
}
