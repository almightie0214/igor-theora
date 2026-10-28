package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConsoleTables(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_table_test.mjs")
	runConsoleBrowser(t, consoleReadRoot, "console_table_views_test.mjs")
}

func consoleScenarioFiles(dir, prefix string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, "_test.mjs") {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no %s scenarios prepared in %s", prefix, dir)
	}
	return names, nil
}

func consoleScenarioList(dir, prefix string, extra ...string) ([]string, error) {
	names, err := consoleScenarioFiles(dir, prefix)
	if err != nil {
		return nil, err
	}
	names = append(names, extra...)
	seen := make(map[string]bool)
	for _, name := range names {
		key := filepath.Clean(name)
		if seen[key] {
			return nil, fmt.Errorf("duplicate console scenario: %s", name)
		}
		seen[key] = true
	}
	return names, nil
}

func runConsoleScenarios(t *testing.T, dir, prefix string, extra ...string) {
	names, err := consoleScenarioList(dir, prefix, extra...)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		runConsoleBrowser(t, dir, name)
	}
}

func checkConsoleScenarioFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"console_route_b_test.mjs", "console_route_a_test.mjs", "console_route_setup.mjs", "other_test.mjs"} {
		writeTestFile(t, filepath.Join(dir, name), "")
	}
	if err := os.Mkdir(filepath.Join(dir, "console_route_dir_test.mjs"), 0700); err != nil {
		t.Fatal(err)
	}
	want := []string{"console_route_a_test.mjs", "console_route_b_test.mjs", "panel_test.mjs"}
	names, err := consoleScenarioList(dir, "console_route_", "panel_test.mjs")
	if err != nil || !reflect.DeepEqual(names, want) {
		t.Fatal(names, err)
	}
	for _, extra := range [][]string{{"./console_route_a_test.mjs"}, {"panel_test.mjs", "panel_test.mjs"}} {
		if names, err := consoleScenarioList(dir, "console_route_", extra...); err == nil || names != nil || !strings.Contains(err.Error(), "duplicate console scenario") {
			t.Fatal("duplicate execution list accepted", names, err)
		}
	}
	for _, input := range []struct{ dir, prefix string }{{dir, "missing_"}, {filepath.Join(dir, "absent"), "console_route_"}} {
		if names, err := consoleScenarioList(input.dir, input.prefix); err == nil || names != nil {
			t.Fatal("missing scenarios accepted", names, err)
		}
	}
}

func checkConsoleModuleCopies(t *testing.T) {
	first := consoleModuleDir(t, "console_dom_fixture.mjs")
	second := consoleModuleDir(t, "console_dom_fixture.mjs")
	for _, name := range []string{"console/lang.js", "console/table.js", "console/views.js", "console_dom_fixture.mjs"} {
		original, err := os.ReadFile(filepath.Join(consoleReadRoot, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(first, filepath.FromSlash(name)), "changed fixture")
		for _, dir := range []string{consoleReadRoot, second} {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil || string(data) != string(original) {
				t.Fatal("fixture write crossed its directory", name, dir, err)
			}
		}
	}
}

func navigationBrowser(t *testing.T) {
	testHome(t)
	t.Run("scenario files", checkConsoleScenarioFiles)
	t.Run("module copies", checkConsoleModuleCopies)
	runConsoleScenarios(t, consoleReadRoot, "console_route_", "console_panel_head_test.mjs", "console_toolbar_test.mjs")
}

func graphBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_graph_interaction_test.mjs")
}

func executionBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_board_columns_test.mjs")
}

func settingsBrowser(t *testing.T) {
	testHome(t)
	runConsoleScenarios(t, consoleReadRoot, "console_account_")
}

func rowsBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleReadRoot, "console_rows_test.mjs")
}

func restartBrowser(t *testing.T) {
	testHome(t)
	dir := consoleModuleDir(t, "console_restart_test.mjs", "console_dom_fixture.mjs", "restart_dom.mjs")
	d := strings.ReplaceAll(mustConsoleAsset(t, "design.js"), "'/static/lang.js'", "'./console/lang.js'")
	ids, err := json.Marshal(accountProviders)
	if err != nil {
		t.Fatal(err)
	}
	d = strings.Replace(d, "import * as V from '/static/views.js';", "import * as V from './console/views.js'; V.setProviderSource(()=>"+string(ids)+".map(id=>({id})));", 1)
	if err := os.WriteFile(filepath.Join(dir, "restart_design.mjs"), []byte(d), 0600); err != nil {
		t.Fatal(err)
	}
	runConsoleBrowser(t, dir, "console_restart_test.mjs")
}
