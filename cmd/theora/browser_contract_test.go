package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleModuleCopies(t *testing.T) {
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
