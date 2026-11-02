package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

type gateCheckRecord struct {
	Argv        []string `json:"argv"`
	OutputEvent int      `json:"output_event"`
	Fulfilled   bool     `json:"fulfilled"`
	packages    []string
}

type goCheck struct {
	packages []string
	timeout  time.Duration
	focused  bool
	uncached bool
}

// Unknown flags stay literal: adding packages must not change build or execution semantics.
func parseGoCheck(argv []string, affected bool) (goCheck, bool) {
	check := goCheck{timeout: 10 * time.Minute}
	if len(argv) < 2 || argv[0] != "go" || argv[1] != "test" {
		return check, false
	}
	seen := make(map[string]bool)
	for i := 2; i < len(argv); i++ {
		arg := argv[i]
		if !strings.HasPrefix(arg, "-") {
			if !goCheckPackage(arg, affected) {
				return check, false
			}
			check.packages = append(check.packages, arg)
			continue
		}
		name, value, equals := strings.Cut(arg, "=")
		if seen[name] || (name != "-count" && name != "-timeout" && name != "-run") {
			return check, false
		}
		seen[name] = true
		if !equals {
			i++
			if i == len(argv) {
				return check, false
			}
			value = argv[i]
		}
		if !check.option(name, value) {
			return check, false
		}
	}
	if len(check.packages) == 0 {
		check.packages = []string{"."}
	}
	return check, true
}

func (check *goCheck) option(name, value string) bool {
	switch name {
	case "-count":
		check.uncached = value == "1"
		return check.uncached
	case "-timeout":
		var err error
		check.timeout, err = time.ParseDuration(value)
		return err == nil && check.timeout >= 0
	case "-run":
		for _, part := range strings.Split(value, "/") {
			if _, err := regexp.Compile(part); err != nil {
				return false
			}
		}
		check.focused = true
		return true
	}
	return false
}

func goCheckPackage(pkg string, affected bool) bool {
	if pkg == "{affected}" {
		return affected
	}
	if pkg == "." || pkg == "./..." {
		return true
	}
	if !strings.HasPrefix(pkg, "./") {
		return false
	}
	name := strings.TrimPrefix(pkg, "./")
	return gatePath(name) && path.Ext(name) != ".go" && !strings.Contains(name, "...") && !strings.ContainsAny(name, "@{}")
}

func combinedGateChecks(commands, checks [][]string, opts *gate.Options, prefix int, selected []string, module, root string) ([][]string, []gateCheckRecord) {
	index := 0
	for i, argv := range commands {
		if len(argv) >= 2 && argv[0] == "go" && argv[1] == "test" {
			index = i
		}
	}
	full, ok := parseGoCheck(commands[index], true)
	if !ok || full.focused || !full.uncached {
		return checks, nil
	}
	packages, known := selectedGoPackages(append(append([]string(nil), selected...), full.packages...), module, root)
	if !known {
		return checks, nil
	}
	var separate [][]string
	var combined []gateCheckRecord
	for _, argv := range checks {
		check, ok := parseGoCheck(argv, false)
		if !ok || check.timeout != full.timeout {
			separate = append(separate, argv)
			continue
		}
		if _, known := selectedGoPackages(check.packages, module, root); !known {
			separate = append(separate, argv)
			continue
		}
		opts.Packages = append(opts.Packages, check.packages...)
		// The selector is the first output event, before auxiliary command pairs.
		combined = append(combined, gateCheckRecord{Argv: argv, OutputEvent: prefix + index + 2, packages: append(check.packages, packages...)})
	}
	return separate, combined
}

func finishCombinedChecks(report gate.Report, combined []gateCheckRecord, module string, runErr error) error {
	for i := range combined {
		entry := &combined[i]
		index := entry.OutputEvent - 1
		if runErr != nil || index >= len(report.Commands) {
			continue
		}
		command := report.Commands[index]
		_, complete := lastCompleteGoTest(gate.Report{Commands: []gate.CommandResult{command}})
		if complete && command.ExitCode == 0 && goCheckOutput(command, entry.packages, module) {
			entry.Fulfilled = true
		}
	}
	for _, entry := range combined {
		if !entry.Fulfilled {
			return fmt.Errorf("combined Task check lacks complete passing Go output: %q", entry.Argv)
		}
	}
	return nil
}

func goCheckOutput(command gate.CommandResult, packages []string, module string) bool {
	passed := passedGatePackages(command, module)
	for _, line := range strings.Split(string(command.Stdout)+"\n"+string(command.Stderr), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 5 && fields[0] == "?" && strings.Join(fields[2:], " ") == "[no test files]" {
			name := strings.TrimPrefix(fields[1], module+"/")
			if fields[1] == module {
				passed["."], passed["./."] = true, true
			} else if module != "" && name != fields[1] && gatePath(name) {
				passed["./"+name] = true
			}
		}
	}
	for _, pkg := range packages {
		if pkg == "./..." && len(passed) > 0 {
			continue
		}
		if !passed[pkg] {
			return false
		}
	}
	return true
}

func combinedChecksText(combined []gateCheckRecord, report gate.Report, runID int64) string {
	var b strings.Builder
	for _, entry := range combined {
		argv, _ := json.Marshal(entry.Argv)
		fmt.Fprintf(&b, "Task check %s: fulfilled=%t", argv, entry.Fulfilled)
		if index := entry.OutputEvent - 1; index < len(report.Commands) {
			actual, _ := json.Marshal(report.Commands[index].Argv)
			fmt.Fprintf(&b, "; actual %s; read_output \"gate-%d-%d\"", actual, runID, entry.OutputEvent)
		} else {
			b.WriteString("; actual command not reached")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (e *Engine) planGateChecks(ctx context.Context, a *attemptState, root string, commands [][]string, opts *gate.Options, prefix int, selected []string) ([][]string, []gateCheckRecord, string) {
	if len(a.task.Checks) == 0 || !gateSkipDefinition(commands) {
		return a.task.Checks, nil, ""
	}
	if root != a.worktree || !goDefaultsKnown(*opts) || !singleGoModule(root) {
		return a.task.Checks, nil, ""
	}
	data, err := e.deps.Git.FileAt(ctx, a.candidate, "go.mod")
	module := gateModule(data)
	if err != nil || module == "" {
		return a.task.Checks, nil, ""
	}
	checks, combined := combinedGateChecks(commands, a.task.Checks, opts, prefix, selected, module, root)
	return checks, combined, module
}

func selectedGoPackages(selected []string, module, root string) ([]string, bool) {
	var packages []string
	for _, pkg := range selected {
		if pkg == "{affected}" {
			continue
		}
		if pkg == module {
			pkg = "."
		} else if strings.HasPrefix(pkg, module+"/") {
			pkg = "./" + strings.TrimPrefix(pkg, module+"/")
		}
		if base, pattern := strings.CutSuffix(pkg, "/..."); pattern {
			if !goCheckPackage(base, false) || !rootGoPackage(root, base) {
				return nil, false
			}
			continue
		}
		if !goCheckPackage(pkg, false) || !rootGoPackage(root, pkg) {
			return nil, false
		}
		packages = append(packages, pkg)
	}
	return packages, true
}

// 저장 기본값은 환경과 독립이므로 설정 파일의 부재가 확인될 때만 합친다.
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
