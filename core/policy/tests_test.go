package policy

import (
	"fmt"
	"strconv"
	"strings"
)

func execAllowedFiles() map[string]bool {
	return map[string]bool{
		"core/agent/boundary_test.go":        true,
		"core/gate/process_test.go":          true,
		"core/gitops/smoke_test.go":          true,
		"cmd/theora/console_browser_test.go": true,
		"cmd/theora/console/browser_test.go": true,
		"cmd/theora/webcheck/web_test.go":    true,
	}
}

func checkExecFiles(root string, allowed map[string]bool) error {
	files, err := sourceFiles(root, "core", "cmd")
	if err != nil {
		return err
	}
	module, _, err := moduleEntries(root)
	if err != nil {
		return err
	}
	for path, file := range files {
		if strings.HasPrefix(path, "core/engine/") && strings.HasSuffix(path, "_test.go") {
			if err := checkEngineGit(file, module); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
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
