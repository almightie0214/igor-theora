package main

import (
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func caseConsoleAssistantSettingsInitialOffDOM(t *testing.T) {
	runAssistantSettingsDOM(t, true)
}

func assistantSettingsFields(t *testing.T, data []byte) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func assistantSettingsFile(t *testing.T, path string) ([]byte, *config.Assistant) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return data, cfg.Assistant
}

func runAssistantSettingsDOM(t *testing.T, initialOff bool) {
	projectHome(t)
	dir, s, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, a := assistantSettingsFile(t, path)
	if a != nil {
		t.Fatal("fixture must start with assistant=nil")
	}
	shell := uiHandlerSignals(s, dir, "127.0.0.1:1234", "127.0.0.1:1", newConsoleSignals())
	c.wakeSettings = func(string) {}
	c.labelLow = func(string) error { return nil }
	c.unlabelLow = func(string) error { return nil }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "localhost:1234"
		if initialOff && r.URL.Path == "/settings/accounts" {
			shell.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	runConsoleBrowser(t, consoleModuleDir(t, "console_assistant_settings_test.mjs", "console_project_route_test.mjs"), "console_assistant_settings_test.mjs", server.URL, dir, fmt.Sprint(initialOff))
	after, a := assistantSettingsFile(t, path)
	fields := assistantSettingsFields(t, after)
	if a != nil || fields["assistant"] != nil {
		t.Fatal("disabled assistant remains in config", string(after))
	}
	if !reflect.DeepEqual(assistantSettingsFields(t, before), fields) {
		t.Fatal("DOM writes changed unrelated config fields")
	}
}
