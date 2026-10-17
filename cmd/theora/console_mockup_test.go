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
	views := servedConsoleText(t, h, "/static/views.js")
	panel := consoleTextSection(t, views, "export function projectPanel", "export function goalIssueCard")
	requireConsoleText(t, panel, "goalLabel(g,true)", "g.summary || g.id", "badge(g.status)", "${progress(g.total,g.done)}", "data-project-tab=\"goals\"", "목표", "개요", "goalIssueCard(g)", "p.path", "p.branch", "/.theora/config/theora.json")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "projectOpen:true", "Goal ${d.goals.length} · 실행 ${d.counts.running} · 대기", "toolbarAction('Goal 추가','goal-add')", "V.projectPanel(data,state.projectTab)", "state.projectTab=projectTab.dataset.projectTab")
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
	views := servedConsoleText(t, h, "/static/views.js")
	cells := consoleTextSection(t, views, "export function quotaCells", "const projectProgress")
	requireConsoleText(t, cells, "q?.connected", "quota-line", "quotaValue(w)", "quotaTone(w)", "w.used_percent", "resetText(w.resets_at)", "한도 정보 없음")
	usage := consoleTextSection(t, views, "export function usage(data,", "export function taskOverview")
	requireConsoleText(t, usage, "goalLabel(goals.find(g=>g.id===r.id)", "by==='goal'", "r.uncached", "<progress")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "$('page-summary').textContent=V.usageSummary(data.total)", "class=\"segments\"", "V.usage(data,state.snapshot.goals,state.usage)")
	for _, file := range []string{"index.html", "views.js", "console.js", "console.css"} {
		if strings.Contains(mustConsoleAsset(t, file), "청구일") {
			t.Fatal("unexpected field in", file)
		}
	}
}

func TestSettingsSecondNav(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	settings := consoleTextSection(t, views, "export function settings", "\n}")
	requireConsoleText(t, settings, "['accounts','Provider 계정']", "['roles','Role·모델']", "['notify','알림']", "class=\"settings-nav\"", "href=\"/settings/${key}\"", "settings-heading", ".theora/config/theora.json", "shownModelsCard(data.models", "roleCards(data.roles")
	requireConsoleText(t, views, "provider-band", "data.login_error?.provider===provider", "error-text\" role=\"alert\"", "class=\"btn-accent\"", "btn-danger", "class=\"model-name\"", "class=\"model-menu\" role=\"listbox\"", "icons.zap", "${esc(r.model)||'모델 선택'} ${icons.down}", "effort-control", "모델 추가", "role-inherited", "설정을 따름", "telegram-token")
	css := servedConsoleText(t, h, "/static/console.css")
	requireConsoleText(t, css, "grid-template-columns:200px minmax(0,1fr)", ".role-grid{display:grid;grid-template-columns:1fr;max-width:560px;gap:0}", "@container (width >= 900px){.role-grid{display:flex;flex-direction:row;max-width:1136px;gap:16px;align-items:flex-start}", ".role-grid .role{margin:0;border-radius:0}", ".error-text", ".effort-control input{appearance:none;width:120px")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "toggleMenu(menuButton)", "menu.hidden=false", "button.setAttribute('aria-expanded','true')", "function autosave(kind)", "state.saveTimer=setTimeout(")
	for _, file := range []string{"index.html", "views.js", "console.js", "console.css"} {
		text := mustConsoleAsset(t, file)
		for _, excluded := range []string{"GitHub 계정", "Merge gate", "위험 구역"} {
			if strings.Contains(text, excluded) {
				t.Fatal(file, excluded)
			}
		}
	}
}
