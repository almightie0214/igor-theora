package main

import (
	"bytes"
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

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

func consoleUsage(ctx context.Context, s *store.Store, project, by string) (consoleRow, error) {
	result, err := consoleUsageRows(ctx, s, by)
	if err != nil {
		return nil, err
	}
	judge := projectJudge(project)
	view, err := judgeView(ctx, s, judge, project, time.Now())
	result["judge"] = view
	if err != nil || view == nil || by != "" && by != "goal" {
		return result, err
	}
	jev, err := s.JudgeUsageBy(ctx, "")
	if err != nil {
		return nil, err
	}
	var all store.JudgeTotal
	for _, row := range result["rows"].([]consoleRow) {
		total := jev[row["id"].(string)]
		row["jev"] = judgeUsageCost(judge, total)
		all.TypeSafeInputTokens += total.TypeSafeInputTokens
		all.TypeSafeRows += total.TypeSafeRows
	}
	result["total"].(consoleRow)["jev"] = judgeUsageCost(judge, all)
	return result, nil
}

func consoleUsageRows(ctx context.Context, s *store.Store, by string) (consoleRow, error) {
	if by == "model" {
		return consoleModelUsage(ctx, s)
	}
	var rows []store.UsageRow
	var err error
	switch by {
	case "", "goal":
		rows, err = s.Usage(ctx, "")
	case "stage":
		rows, err = s.StageUsage(ctx)
	default:
		return nil, consoleInvalid("by must be goal, stage or model")
	}
	if err != nil {
		return nil, err
	}
	if by == "" || by == "goal" {
		goals, _, _, err := consoleTasks(ctx, s)
		if err != nil {
			return nil, err
		}
		rank := map[string]int{}
		for i, goal := range goals {
			rank[goal["id"].(string)] = i + 1
		}
		sort.Slice(rows, func(i, j int) bool {
			a, b := rank[rows[i].ID], rank[rows[j].ID]
			if a == 0 || b == 0 {
				if a != b {
					return b == 0
				}
				return rows[i].ID < rows[j].ID
			}
			return a < b
		})
	}
	result := []consoleRow{}
	var total store.UsageRow
	for _, row := range rows {
		result = append(result, consoleUsageRow(row))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	return consoleRow{"rows": result, "total": consoleUsageRow(total)}, nil
}

func consoleUsageRow(row store.UsageRow) consoleRow {
	return consoleRow{"id": row.ID, "runs": row.Runs, "failed": row.Failed, "uncached": row.Input - row.Cached, "input": row.Input, "cached": row.Cached, "output": row.Output}
}
