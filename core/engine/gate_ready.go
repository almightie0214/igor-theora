package engine

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
)

var ErrGateUnrunnable = errors.New("gate_unrunnable")

// CheckGateRunnable checks the checkout's definition without running commands.
// Relative paths belong to the attempt worktree and may be made by an earlier command.
func CheckGateRunnable(project string) error {
	data, err := fileio.ReadFile(filepath.Join(project, "theora.gate.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	code := lang.Current()
	if err != nil {
		return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "theora.gate.json을 읽거나 해석하지 못했다: %v. 등록 전에 gate를 고친다"), err))
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "theora.gate.json을 읽거나 해석하지 못했다: %v. 등록 전에 gate를 고친다"), err))
	}
	missing := missingGateExecutables(definition)
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrGateUnrunnable, fmt.Sprintf(lang.Text(code, "gate 명령 실행 파일을 찾을 수 없다: %s (theora.gate.json). 등록 전에 gate를 고친다"), strings.Join(missing, ", ")))
}

func missingGateExecutables(definition config.Gate) []string {
	seen := make(map[string]bool)
	var missing []string
	checkFile := func(file string) {
		if file == "" || seen[file] {
			return
		}
		seen[file] = true
		if !filepath.IsAbs(file) && strings.ContainsAny(file, `/\`) {
			return
		}
		if err := gate.LookPath(file); err != nil {
			missing = append(missing, file)
		}
	}
	for _, p := range definition.Prepare {
		if len(p.Argv) > 0 {
			checkFile(p.Argv[0])
		}
	}
	for _, argv := range append(definition.CommandArgvs(), definition.Affected) {
		if len(argv) > 0 {
			checkFile(argv[0])
		}
	}
	for _, test := range definition.Tests {
		checkTestRunner(definition.Prepare, test, checkFile, func(name string) {
			if !seen[name] {
				seen[name] = true
				missing = append(missing, name)
			}
		})
	}
	return missing
}

func checkTestRunner(prepare []config.GatePrepare, test config.GateTest, checkFile, markMissing func(string)) {
	switch test.Runner {
	case "go":
		checkFile("go")
	case "vitest", "node-test":
		checkFile("node")
	case "pytest":
		if prepareProvidesVenv(prepare, test.Dir) || hasAnyExecutable("pytest", "python3", "python") {
			return
		}
		markMissing("pytest")
	}
}

func prepareProvidesVenv(prepare []config.GatePrepare, dir string) bool {
	target := ""
	if dir != "" && dir != "." {
		target = path.Join(dir, ".venv")
	}
	for _, p := range prepare {
		for _, out := range p.Outputs {
			if out == ".venv" || (target != "" && out == target) {
				return true
			}
		}
	}
	return false
}

func hasAnyExecutable(names ...string) bool {
	for _, name := range names {
		if err := gate.LookPath(name); err == nil {
			return true
		}
	}
	return false
}
