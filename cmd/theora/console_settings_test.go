package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

// Check settings values, failures and the read-only budget HTTP path.
func TestSettingsBudgetCard(t *testing.T) {
	t.Parallel()
	dir, s, _, h := limitsConsole(t)
	writeTestFile(t, filepath.Join(dir, "theora.budget.json"), `{"core_lines":10,"core_package_lines":10,"cmd_theora_lines":20,"core_packages":2,"sqlite_tables":2}`)
	writeTestFile(t, filepath.Join(dir, "core", "demo", "source.go"), "package demo\nvar A = 1\n")
	writeTestFile(t, filepath.Join(dir, "cmd", "theora", "source.go"), "package main\nvar B = 2\n")
	writeTestFile(t, filepath.Join(dir, "core", "store", "schema.sql"), "CREATE TABLE tasks (id INTEGER);\n")
	var result struct {
		Budget struct {
			Limits   map[string]int `json:"limits"`
			Measured map[string]int `json:"measured"`
			Root     string         `json:"root"`
			Error    string         `json:"error"`
		} `json:"budget"`
		Limits map[string]int `json:"limits"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings")), &result); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings/budget")), &result.Budget); err != nil {
		t.Fatal(err)
	}
	if result.Budget.Root != dir || result.Budget.Error != "" || result.Limits["max_parallel_tasks"] != 2 {
		t.Fatal(result)
	}
	for key, measured := range map[string]int{"core_lines": 2, "core_package_lines": 2, "cmd_theora_lines": 2, "core_packages": 1, "sqlite_tables": 1} {
		limit := 10
		if key == "cmd_theora_lines" {
			limit = 20
		}
		if key == "core_packages" || key == "sqlite_tables" {
			limit = 2
		}
		if result.Budget.Limits[key] != limit || result.Budget.Measured[key] != measured {
			t.Fatalf("%s: %+v", key, result.Budget)
		}
	}
	settingsBudgetView(t, h)
	settingsBudgetFailure(t, s, dir)
	if r := consolePost(h, "/settings/budget", `{}`); r.Code != http.StatusMethodNotAllowed {
		t.Fatal("budget must be read only", r.Code)
	}
}

func settingsBudgetView(t *testing.T, h http.Handler) {
	page := servedConsoleText(t, h, "/settings/budget")
	if !strings.Contains(page, "console.js") {
		t.Fatal("limits settings page missing")
	}
}

func settingsBudgetFailure(t *testing.T, s *store.Store, dir string) {
	writeTestFile(t, filepath.Join(dir, "core", "demo", "source.go"), "package demo\nvar A = \"\n")
	for _, mode := range []string{"measurement", "read"} {
		if mode == "read" {
			writeTestFile(t, filepath.Join(dir, "theora.budget.json"), `{}`)
		}
		var failed map[string]json.RawMessage
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings")), &failed); err != nil {
			t.Fatal(err)
		}
		var budget map[string]any
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings/budget")), &budget); err != nil {
			t.Fatal(err)
		}
		if len(budget) != 1 || budget["error"] == "" || budget["error"] == nil || failed["roles"] == nil {
			t.Fatal(mode, budget, failed)
		}
	}
}

func TestConsoleFastToggleSendsDefault(t *testing.T) {
	t.Parallel()
	dir, s, _, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	for _, tier := range []string{"", "default"} {
		writeTestFile(t, path, `{"roles":{"implementer":{"service_tier":"priority"},"maestro":{"service_tier":"`+tier+`"}}}`)
		var settings struct {
			Roles    map[string][]map[string]any `json:"roles"`
			Revision string                      `json:"revision"`
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings")), &settings); err != nil {
			t.Fatal(err)
		}
		got, _ := settings.Roles["maestro"][0]["service_tier"].(string)
		if got != tier {
			t.Fatalf("settings tier = %q; want stored %q", got, tier)
		}
		settings.Roles["maestro"][0]["service_tier"] = "default"
		body, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		if r := consolePost(h, "/settings/roles", string(body)); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		var saved struct{ Roles map[string][]map[string]any }
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings")), &saved); err != nil {
			t.Fatal(err)
		}
		if saved.Roles["maestro"][0]["service_tier"] != "default" {
			t.Fatal("fast off was not saved", saved.Roles)
		}
	}
}

func TestConsoleSettingsPublicFieldsAndRevision(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "codex-auth.json"), `{"account_id":"account","access_token":"secret-access","refresh_token":"secret-refresh","expires_at":"2026-10-10T00:00:00Z"}`)
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "telegram.json"), `{"token":"secret-bot","chat_title":"Test chat"}`)
	result, err := consoleSettings(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if result["revision"] != hex.EncodeToString(sum[:]) {
		t.Fatal(result)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"account", "Test chat", "2026-10-10T00:00:00Z"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "secret-") || strings.Contains(text, "access_token") {
		t.Fatal("secrets in settings", text)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(data) != string(after) {
		t.Fatalf("config changed: %s %v", after, err)
	}
}
