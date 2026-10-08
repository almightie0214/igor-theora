package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Check the embedded browser expressions alongside the settings HTTP path.
// Browser execution itself remains an operational console check.
func TestConsoleFastToggleSendsDefault(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"console/console.js": "input('fast').checked?'priority':'default'",
		"console/views.js":   "r.service_tier==='priority'?'checked':''",
	} {
		data, err := consoleFiles.ReadFile(path)
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s missing %q: %v", path, want, err)
		}
	}
	data, _ := consoleFiles.ReadFile("console/console.js")
	if !strings.Contains(string(data), "if(key==='service_tier'&&!saved)saved='default';") {
		t.Fatal("unchanged off toggle must not enable Save")
	}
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
	calls := []string{}
	models := func(_ context.Context, project, provider string) []string {
		if project != dir {
			t.Fatal(project)
		}
		calls = append(calls, provider)
		return []string{"candidate"}
	}
	result, err := consoleSettings(context.Background(), dir, models)
	if err != nil {
		t.Fatal(err)
	}
	if result["revision"] != hex.EncodeToString(sum[:]) || strings.Join(calls, ",") != "codex,xai" {
		t.Fatal(result, calls)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"account", "Test chat", "candidate", "2026-10-10T00:00:00Z"} {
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
