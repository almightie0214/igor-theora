package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleTables(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_table_test.mjs", "restart_dom.mjs"), "console_table_test.mjs")
	runConsoleBrowser(t, consoleModuleDir(t, "console_table_views_test.mjs", "restart_dom.mjs"), "console_table_views_test.mjs")
}

// Names every prepared scenario the pattern selects, so adding one needs no change here.
func consoleScenarioFiles(t *testing.T, dir, prefix string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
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
		t.Fatalf("no %s scenarios prepared in %s", prefix, dir)
	}
	return names
}

func runConsoleScenarios(t *testing.T, dir, prefix string) {
	for _, name := range consoleScenarioFiles(t, dir, prefix) {
		runConsoleBrowser(t, dir, name)
	}
}

func navigationBrowser(t *testing.T) {
	testHome(t)
	runConsoleScenarios(t, consoleScenarioDir(t, "console_route_", "console_dom_fixture.mjs", "rows_dom.mjs"), "console_route_")
	runConsoleBrowser(t, consoleModuleDir(t, "console_panel_head_test.mjs", "console_dom_fixture.mjs"), "console_panel_head_test.mjs")
	runConsoleBrowser(t, consoleModuleDir(t, "console_toolbar_test.mjs", "console_dom_fixture.mjs"), "console_toolbar_test.mjs")
}

func graphBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_graph_interaction_test.mjs", "console_dom_fixture.mjs"), "console_graph_interaction_test.mjs")
}

func executionBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_board_columns_test.mjs", "console_dom_fixture.mjs"), "console_board_columns_test.mjs")
}

func settingsBrowser(t *testing.T) {
	testHome(t)
	runConsoleScenarios(t, consoleScenarioDir(t, "console_account_", "console_dom_fixture.mjs", "console_account_setup.mjs"), "console_account_")
}

func rowsBrowser(t *testing.T) {
	testHome(t)
	runConsoleBrowser(t, consoleModuleDir(t, "console_rows_test.mjs", "console_dom_fixture.mjs", "rows_dom.mjs"), "console_rows_test.mjs")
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
