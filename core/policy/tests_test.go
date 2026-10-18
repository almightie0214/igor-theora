package policy

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Ratchet: increases require a TESTS.md contract and its named test in the same
// diff. Cleanup tasks lower these values to their measured token-line counts.
func testLineCeilings() map[string]int {
	return map[string]int{
		"cmd/affected":       242,
		"cmd/gatetest":       294,
		"cmd/structurecheck": 641,
		"cmd/theora":         38162,
		"core/agent":         10477,
		"core/briefer":       461,
		"core/claude":        1448,
		"core/codex":         4283,
		"core/config":        2348,
		"core/engine":        41755,
		"core/gate":          1165,
		"core/gitops":        3444,
		"core/graph":         1472,
		"core/policy":        1231,
		"core/store":         14845,
	}
}

// Transitional list measured at test-rules. Entries may only be removed or
// replaced within their package by the five final smoke files in DESIGN §3.3.
func execAllowedFiles() map[string]bool {
	return map[string]bool{
		"core/agent/assistant_ask_test.go":              true,
		"core/agent/skills_test.go":                     true,
		"core/agent/tools_test.go":                      true,
		"core/engine/assistant_ask_test.go":             true,
		"core/engine/fake_git_contract_test.go":         true,
		"core/engine/fixture_test.go":                   true,
		"core/engine/jev_selection_test.go":             true,
		"core/engine/race_test.go":                      true,
		"core/gate/command_test.go":                     true,
		"core/gate/lowil_test.go":                       true,
		"core/gate/observe_test.go":                     true,
		"core/gate/process_test.go":                     true,
		"core/gitops/git_command_test.go":               true,
		"core/gitops/gitops_test.go":                    true,
		"core/gitops/hosting_test.go":                   true,
		"core/gitops/push_test.go":                      true,
		"core/gitops/repo_test.go":                      true,
		"core/store/execution_test.go":                  true,
		"cmd/gatetest/main_test.go":                     true,
		"cmd/structurecheck/main_test.go":               true,
		"cmd/theora/change_hub_test.go":                 true,
		"cmd/theora/console_assistant_settings_test.go": true,
		"cmd/theora/console_assistant_test.go":          true,
		"cmd/theora/console_credits_test.go":            true,
		"cmd/theora/console_design_metadata_test.go":    true,
		"cmd/theora/console_design_models_test.go":      true,
		"cmd/theora/console_done_test.go":               true,
		"cmd/theora/console_engine_menu_test.go":        true,
		"cmd/theora/console_execution_test.go":          true,
		"cmd/theora/console_execution_view_test.go":     true,
		"cmd/theora/console_lifecycle_test.go":          true,
		"cmd/theora/console_mcp_test.go":                true,
		"cmd/theora/console_project_views_test.go":      true,
		"cmd/theora/console_restart_test.go":            true,
		"cmd/theora/console_rows_test.go":               true,
		"cmd/theora/console_shell_test.go":              true,
		"cmd/theora/console_table_test.go":              true,
		"cmd/theora/console_toast_test.go":              true,
		"cmd/theora/console_usage_panel_test.go":        true,
		"cmd/theora/console_visual_test.go":             true,
		"cmd/theora/execution_contract_test.go":         true,
		"cmd/theora/execution_endpoint_test.go":         true,
		"cmd/theora/gate_test.go":                       true,
		"cmd/theora/parent_boundary_test.go":            true,
		"cmd/theora/parent_signals_test.go":             true,
		"cmd/theora/parent_test.go":                     true,
		"cmd/theora/project_fixture_test.go":            true,
		"cmd/theora/project_test.go":                    true,
		"cmd/theora/run_control_test.go":                true,
		"cmd/theora/run_test.go":                        true,
		"cmd/theora/ui_stop_test.go":                    true,
		"cmd/theora/ui_test.go":                         true,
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

func TestTestLineCeiling(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		root := filepath.Join("..", "..")
		if err := checkTestLines(root, testLineCeilings()); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name     string
		ceilings map[string]int
		want     string
	}{
		{"equal", map[string]int{"core/p": 4, "cmd/other": 2}, ""},
		{"below", map[string]int{"core/p": 5, "cmd/other": 3}, ""},
		{"package_over", map[string]int{"core/p": 3, "cmd/other": 100}, "core/p: 4 test token lines > 3"},
		{"total_over", map[string]int{"core/p": 3, "cmd/other": 2}, "test token lines >"},
		{"unlisted", map[string]int{"core/p": 100}, "cmd/other: 2 test token lines > 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{
				"core/p/a_test.go":    "// comment\npackage p\n\nconst Text = `first\n\nlast`\n",
				"cmd/other/a_test.go": sourceLines(2),
				"core/p/a.go":         sourceLines(100),
				"core/only/a.go":      sourceLines(10),
				"cmd/other/a.go":      sourceLines(20),
				"outside/a_test.go":   sourceLines(100),
			})
			tests, production, err := MeasureTests(root)
			if err != nil || !reflect.DeepEqual(tests, map[string]int{"core/p": 4, "cmd/other": 2}) ||
				!reflect.DeepEqual(production, map[string]int{"core/p": 100, "core/only": 10, "cmd/other": 20}) {
				t.Fatalf("tests=%v production=%v err=%v", tests, production, err)
			}
			err = checkTestLines(root, tc.ceilings)
			if (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want))) {
				t.Fatalf("got %v; want %q", err, tc.want)
			}
		})
	}
	t.Run("invalid_source", func(t *testing.T) {
		root := fixtureRoot(t, map[string]string{"cmd/other/a_test.go": "package"})
		if err := checkTestLines(root, testLineCeilings()); err == nil {
			t.Fatal("accepted invalid Go source")
		}
	})
}

func TestExecAllowedFiles(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		if err := checkExecFiles(filepath.Join("..", ".."), execAllowedFiles()); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name, path, source string
		allowed            bool
		want               bool
	}{
		{"outside_core", "core/p/a_test.go", "package p\nimport _ \"os/exec\"", false, true},
		{"outside_cmd", "cmd/other/a_test.go", "package p\nimport command `os/exec`", false, true},
		{"allowed", "core/p/a_test.go", "package p\nimport . \"os/exec\"", true, false},
		{"production", "cmd/other/a.go", "package p\nimport _ \"os/exec\"", false, false},
		{"comment", "core/p/a_test.go", "package p\n// import _ \"os/exec\"", false, false},
		{"excluded", "core/p/a_windows_test.go", "//go:build windows\n\npackage p\nimport _ \"os/exec\"", false, true},
		{"invalid", "cmd/other/a_test.go", "package", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureRoot(t, map[string]string{tc.path: tc.source})
			err := checkExecFiles(root, map[string]bool{tc.path: tc.allowed})
			if (err != nil) != tc.want {
				t.Fatalf("got %v; want error=%v", err, tc.want)
			}
		})
	}
}
