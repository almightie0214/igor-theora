package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleTables(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_table_test.mjs", "restart_dom.mjs"), "console_table_test.mjs")
	runConsoleBrowser(t, consoleModuleDir(t, "console_table_views_test.mjs", "restart_dom.mjs"), "console_table_views_test.mjs")
}

func navigationBrowser(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_project_route_test.mjs"), "console_project_route_test.mjs", "done-views")
	runConsoleBrowser(t, consoleModuleDir(t, "console_panel_head_test.mjs", "console_project_route_test.mjs"), "console_panel_head_test.mjs")
	runConsoleBrowser(t, consoleModuleDir(t, "console_toolbar_test.mjs", "console_project_route_test.mjs"), "console_toolbar_test.mjs")
}

func graphBrowser(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_graph_interaction_test.mjs", "console_project_route_test.mjs"), "console_graph_interaction_test.mjs")
}

func executionBrowser(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_board_columns_test.mjs", "console_project_route_test.mjs"), "console_board_columns_test.mjs")
}

func settingsBrowser(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_account_table_test.mjs", "console_project_route_test.mjs"), "console_account_table_test.mjs")
}

func rowsBrowser(t *testing.T) {
	runConsoleBrowser(t, consoleModuleDir(t, "console_rows_test.mjs", "console_project_route_test.mjs", "rows_dom.mjs"), "console_rows_test.mjs")
}

func restartBrowser(t *testing.T) {
	dir := consoleModuleDir(t, "console_restart_test.mjs", "console_project_route_test.mjs", "restart_dom.mjs")
	d := mustConsoleAsset(t, "design.js")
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
