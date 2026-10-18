package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestProjectsGoalRowsShowSummary(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"with-summary","title":"Short title","summary":"Longer explanation","spec":"s","tasks":[{"id":"a","title":"A","spec":"s","touches":["a.txt"]}]}`)
	addSeqGoal(t, s, `{"id":"without-summary","title":"Other title","spec":"s","tasks":[{"id":"b","title":"B","spec":"s","touches":["b.txt"]}]}`)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	var snapshot struct {
		Goals []consoleRow `json:"goals"`
	}
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, goal := range snapshot.Goals {
		switch goal["id"] {
		case "with-summary":
			if goal["summary"] != "Longer explanation" || goal["title"] != "Short title" || goal["seq"] != float64(4) || goal["total"] != float64(1) || goal["status"] != "open" {
				t.Fatal(goal)
			}
			found++
		case "without-summary":
			if goal["summary"] != "" || goal["seq"] != float64(5) {
				t.Fatal(goal)
			}
			found++
		}
	}
	if found != 2 {
		t.Fatal(snapshot.Goals)
	}
}

func TestUsageAccountPanelFields(t *testing.T) {
	t.Parallel()
	dir, s, _, h := writeConsole(t)
	consoleAccountFile(t, dir, "codex", "codex-2", "test@example.invalid", "account")
	at := time.Date(2026, 10, 7, 1, 0, 0, 0, time.UTC)
	reset := at.Add(2 * time.Hour)
	quota := store.Quota{Plan: "pro", Credits: "12.50", Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: 85, ResetsAt: reset, Severity: "warning"}}}
	if err := s.SaveQuota(context.Background(), "codex-2", quota, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuotaError(context.Background(), "codex-2", "last query failed", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var account consoleRow
	for _, row := range consoleRows(t, h, "/api/quotas") {
		if row["key"] == "codex-2" {
			account = row
		}
	}
	for key, want := range map[string]any{"plan": "pro", "credits": "12.50", "error": "last query failed", "observed_at": at.Format(time.RFC3339Nano), "error_at": at.Add(time.Minute).Format(time.RFC3339Nano)} {
		if account[key] != want {
			t.Fatalf("%s: got %v want %v", key, account[key], want)
		}
	}
	windows, ok := account["windows"].([]any)
	if !ok || len(windows) != 1 {
		t.Fatal(account)
	}
	window := windows[0].(map[string]any)
	if window["resets_at"] != reset.Format(time.RFC3339Nano) || window["used_percent"] != float64(85) || window["severity"] != "warning" {
		t.Fatal(window)
	}
	for _, file := range []string{"index.html", "views.js", "console.js", "console.css"} {
		if strings.Contains(mustConsoleAsset(t, file), "청구일") {
			t.Fatal("unexpected field in", file)
		}
	}
}

func TestSettingsSecondNav(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"index.html", "views.js", "console.js", "console.css"} {
		text := mustConsoleAsset(t, file)
		for _, excluded := range []string{"GitHub 계정", "Merge gate", "위험 구역"} {
			if strings.Contains(text, excluded) {
				t.Fatal(file, excluded)
			}
		}
	}
}
