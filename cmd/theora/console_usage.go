package main

import (
	"bytes"
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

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
// the priced judge share of each. Cost is empty when the judge is configured but never used.
type usageReport struct {
	Rows  []store.UsageRow
	Cost  map[string]string
	Total string
	View  consoleRow
	judge *config.Judge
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
	report := usageReport{Rows: rows, View: view, Cost: map[string]string{}, judge: judge}
	var all store.JudgeTotal
	for _, row := range rows {
		report.Cost[row.ID] = judgeUsageCost(judge, jev[row.ID])
		all.TypeSafeInputTokens += jev[row.ID].TypeSafeInputTokens
		all.TypeSafeRows += jev[row.ID].TypeSafeRows
	}
	report.Total = judgeUsageCost(judge, all)
	return report, nil
}

func consoleUsage(ctx context.Context, s *store.Store, project, by string) (consoleRow, error) {
	if by != "" && by != "goal" {
		return nil, consoleInvalid("by must be goal")
	}
	report, err := readUsage(ctx, s, project, "")
	if err != nil {
		return nil, err
	}
	goals, _, _, err := consoleTasks(ctx, s)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{}
	for i, goal := range goals {
		rank[goal["id"].(string)] = i + 1
	}
	sort.Slice(report.Rows, func(i, j int) bool {
		a, b := rank[report.Rows[i].ID], rank[report.Rows[j].ID]
		if a == 0 || b == 0 {
			if a != b {
				return b == 0
			}
			return report.Rows[i].ID < report.Rows[j].ID
		}
		return a < b
	})
	result := []consoleRow{}
	var total store.UsageRow
	for _, row := range report.Rows {
		result = append(result, consoleUsageRow(row, report.Cost[row.ID]))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	return consoleRow{"rows": result, "total": consoleUsageRow(total, report.Total), "judge": report.View}, nil
}

func consoleUsageRow(row store.UsageRow, cost string) consoleRow {
	return consoleRow{"id": row.ID, "runs": row.Runs, "failed": row.Failed, "uncached": row.Input - row.Cached, "input": row.Input, "cached": row.Cached, "output": row.Output, "jev": cost}
}
