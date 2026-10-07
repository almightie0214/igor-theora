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

func TestConsoleSettingsPublicFieldsAndRevision(t *testing.T) {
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
