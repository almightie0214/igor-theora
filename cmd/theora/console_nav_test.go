package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func navScript(t *testing.T) string {
	data, err := consoleFiles.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConsoleSettingsBudgetSplit(t *testing.T) {
	t.Parallel()
	dir, _, _, h := limitsConsole(t)
	// No budget manifest/source tree is needed to query the normal settings.
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	var settings map[string]json.RawMessage
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &settings) != nil || settings["roles"] == nil || settings["budget"] != nil {
		t.Fatal(out.Code, out.Body)
	}
	writeTestFile(t, filepath.Join(dir, "theora.budget.json"), `{"core_lines":10,"core_package_lines":10,"cmd_theora_lines":20,"core_packages":2,"sqlite_tables":2}`)
	writeTestFile(t, filepath.Join(dir, "core", "demo", "source.go"), "package demo\nvar A = 1\n")
	writeTestFile(t, filepath.Join(dir, "cmd", "theora", "source.go"), "package main\nvar B = 2\n")
	writeTestFile(t, filepath.Join(dir, "core", "store", "schema.sql"), "CREATE TABLE tasks (id INTEGER);\n")
	for _, tc := range []struct {
		method, site string
		code         int
	}{{"GET", "", 200}, {"GET", "same-origin", 200}, {"GET", "none", 200}, {"GET", "cross-site", 403}, {"GET", "same-site", 403}, {"POST", "same-origin", 405}} {
		out := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "http://localhost:1234/api/settings/budget", nil)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		h.ServeHTTP(out, req)
		if out.Code != tc.code {
			t.Fatal(tc, out.Code, out.Body)
		}
		if tc.code == 200 {
			var budget struct {
				Limits, Measured map[string]int
				Error            string
			}
			if err := json.Unmarshal(out.Body.Bytes(), &budget); err != nil || budget.Error != "" || budget.Limits["core_lines"] != 10 || budget.Measured["core_lines"] != 2 {
				t.Fatal(budget, err, out.Body)
			}
		}
	}
}
