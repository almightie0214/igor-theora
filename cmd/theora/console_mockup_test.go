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
	addSeqGoal(t, s, `{"id":"with-summary","title":"Short title","summary":"Longer explanation","spec":"s","tasks":[{"id":"a","title":"A","spec":"s"}]}`)
	addSeqGoal(t, s, `{"id":"without-summary","title":"Other title","spec":"s","tasks":[{"id":"b","title":"B","spec":"s"}]}`)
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
			if goal["summary"] != "Longer explanation" || goal["title"] != "Short title" || goal["seq"] != float64(3) || goal["total"] != float64(1) || goal["status"] != "open" {
				t.Fatal(goal)
			}
			found++
		case "without-summary":
			if goal["summary"] != "" || goal["seq"] != float64(4) {
				t.Fatal(goal)
			}
			found++
		}
	}
	if found != 2 {
		t.Fatal(snapshot.Goals)
	}
	views := servedConsoleText(t, h, "/static/views.js")
	panel := consoleTextSection(t, views, "export function projectPanel", "const releaseStepOrder")
	requireConsoleText(t, panel, "goalLabel(g,true)", "g.summary || g.id", "badge(g.status)", "${g.done}/${g.total}", "data-project-tab=\"goals\"", "목표", "개요", "releaseCard(d.release,p)", "p.path", "p.branch", "p.release_branch", "/.theora/config/theora.json")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "projectOpen:true", "Goal ${d.goals.length} · 실행 ${d.counts.running} · 대기", "V.actionButton('Goal 추가','goal-add')", "V.projectPanel(state.snapshot,state.projectTab)", "state.projectTab=projectTab.dataset.projectTab")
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
	panel := consoleTextSection(t, views, "export function accountPanel", "const projectProgress")
	requireConsoleText(t, panel, "분석", "쿼터 ·", "q.plan", "q.credits", "q.provider==='codex'", "w.resets_at", "q.observed_at", "q.error", "q.error_at", "resetText(w.resets_at)", "w.used_percent", "quotaTone(w)")
	rows := consoleTextSection(t, views, "export function accountUsage", "export function accountPanel")
	requireConsoleText(t, rows, "class=\"group\"", "accounts.length", "q.connected", "data-usage-account", "quota-line", "quotaValue(w)", "theora login --provider", "/settings/accounts")
	usage := consoleTextSection(t, views, "export function usage(data,", "export function taskOverview")
	requireConsoleText(t, usage, "goalLabel(goals.find(g=>g.id===r.id)", "by==='goal'", "r.uncached", "<progress")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "state.account=account.dataset.usageAccount", "q.key===state.account && q.connected", "V.accountPanel(q)", "$('page-summary').textContent=V.usageSummary(data.total)", "class=\"segments\"", "V.usage(data,state.snapshot.goals,state.usage)")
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
	requireConsoleText(t, settings, "['accounts','Provider 계정']", "['roles','Role·모델']", "['notify','알림']", "class=\"settings-nav\"", "href=\"/settings/${key}\"", "settings-heading", ".theora/config/theora.json", "변경은 다음 theora run 시작부터 적용", "shownModelsCard(data.models", "roleCards(data.roles")
	requireConsoleText(t, views, "provider-band", "data.login_error?.provider===provider", "error-text\" role=\"alert\"", "class=\"btn-accent\"", "btn-danger", "data-model-toggle", "model-edit\" hidden", "⚡", "${esc(r.model)||'모델 선택'} ›", "effort-control", "+ 모델 추가", "role-inherited", "설정을 따름", "telegram-token")
	css := servedConsoleText(t, h, "/static/console.css")
	requireConsoleText(t, css, "grid-template-columns:200px minmax(0,1fr)", ".role-grid{display:grid;grid-template-columns:1fr;max-width:560px;gap:16px}", "@container (width >= 900px){.role-grid{display:flex;flex-direction:row;max-width:1136px;gap:16px;align-items:flex-start}", "border-radius:10px", ".error-text", "text-transform:capitalize")
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "[data-model-toggle]", "edit.hidden=!edit.hidden", "toggle.setAttribute('aria-expanded'", "function autosave(kind)", "state.saveTimer=setTimeout(")
	for _, file := range []string{"index.html", "views.js", "console.js", "console.css"} {
		text := mustConsoleAsset(t, file)
		for _, excluded := range []string{"GitHub 계정", "Merge gate", "위험 구역"} {
			if strings.Contains(text, excluded) {
				t.Fatal(file, excluded)
			}
		}
	}
}
