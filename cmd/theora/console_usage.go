package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func reservedGoalLabel(id string) string {
	code := lang.Current()
	switch id {
	case store.DesignGoal:
		return lang.Text(code, "설계 대화")
	case store.RetroGoal:
		return lang.Text(code, "회고")
	case store.LanesGoal:
		return lang.Text(code, "보조 실행")
	case store.CheckGoal:
		return lang.Text(code, "착륙 점검")
	case store.WikiGoal:
		return lang.Text(code, "위키")
	default:
		return ""
	}
}

func usageRowLabel(goal, id string) string {
	target := id
	if goal != "" {
		target = goal
	}
	if label := reservedGoalLabel(target); label != "" {
		return label
	}
	return id
}

func consoleUsageRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/usage-view", method: http.MethodGet, shell: true},
		{path: "/usage", method: http.MethodGet, shell: true, serve: consoleUsageRead},
		{match: consoleUsageAddress, method: http.MethodGet, serve: consoleUsageRead},
	}
}

func consoleUsageAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 2 && parts[0] == "usage" && parts[1] != ""
}

func consoleUsageRead(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
	if r.URL.Path == "/usage" {
		w.Header().Set("Vary", "Accept")
	}
	if consoleUsagePage(r) {
		consoleAsset(w, r, target.Path, "index.html", "text/html; charset=utf-8")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var output bytes.Buffer
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if err := usageOutput(r.Context(), target.Store, parts[1:], &output, target.Path); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_, _ = w.Write(output.Bytes())
}

func consoleUsagePage(r *http.Request) bool {
	return r.URL.Path == "/usage" && consoleAcceptsHTML(r.Header.Get("Accept"))
}

// The CLI table and the console read this one view: run counts and tokens per Goal or Task, and
// the priced TypeSafe share of each. A Goal with no TypeSafe row has an empty cost.
type usageReport struct {
	Rows  []store.UsageRow
	Cost  map[string]string
	Total string
	View  consoleRow
}

func readUsage(ctx context.Context, s *store.Store, project, goal string) (usageReport, error) {
	rows, err := s.Usage(ctx, goal)
	if err != nil {
		return usageReport{}, err
	}
	judge := projectJudge(project)
	view, err := judgeView(ctx, s, judge, project, time.Now())
	if err != nil {
		return usageReport{}, err
	}
	jev, err := s.JudgeUsageBy(ctx, goal)
	if err != nil {
		return usageReport{}, err
	}
	report := usageReport{Rows: rows, View: view, Cost: map[string]string{}}
	var all store.JudgeTotal
	for _, row := range rows {
		report.Cost[row.ID] = judgeUsageCost(judge, jev[row.ID])
		all.TypeSafeInputTokens += jev[row.ID].TypeSafeInputTokens
		all.TypeSafeRows += jev[row.ID].TypeSafeRows
	}
	report.Total = judgeUsageCost(judge, all)
	return report, nil
}
