package policy

import (
	"fmt"
	"strconv"
	"strings"
)

// Ratchet: increases require a TESTS.md contract and its named test in the same
// diff. Cleanup tasks lower these values to their measured token-line counts.
func testLineCeilings() map[string]int {
	return map[string]int{
		"cmd/affected":       195,
		"cmd/gatetest":       74,
		"cmd/structurecheck": 123,
		"cmd/theora":         10099,
		"core/agent":         4659,
		"core/briefer":       395,
		"core/claude":        1100,
		"core/codex":         2252,
		"core/config":        904,
		"core/engine":        10932,
		"core/gate":          439,
		"core/gitops":        1284,
		"core/graph":         835,
		"core/policy":        1048,
		"core/store":         6298,
	}
}

func execAllowedFiles() map[string]bool {
	return map[string]bool{
		"core/agent/boundary_test.go":           true,
		"core/engine/fake_git_contract_test.go": true,
		"core/gate/process_test.go":             true,
		"core/gitops/smoke_test.go":             true,
		"cmd/theora/console_browser_test.go":    true,
	}
}

func checkTestLines(root string, ceilings map[string]int) error {
	tests, _, err := MeasureTests(root)
	if err != nil {
		return err
	}
	var total, limit int
	for _, count := range ceilings {
		limit += count
	}
	for dir, count := range tests {
		if count > ceilings[dir] {
			return fmt.Errorf("%s: %d test token lines > %d", dir, count, ceilings[dir])
		}
		total += count
	}
	if total > limit {
		return fmt.Errorf("total: %d test token lines > %d", total, limit)
	}
	return nil
}

func checkExecFiles(root string, allowed map[string]bool) error {
	files, err := sourceFiles(root, "core", "cmd")
	if err != nil {
		return err
	}
	for path, file := range files {
		if !strings.HasSuffix(path, "_test.go") || allowed[path] {
			continue
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if name == "os/exec" {
				return fmt.Errorf("%s: os/exec outside allowed test files", path)
			}
		}
	}
	return nil
}
