package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func compareReportPath(path, prefix string) bool {
	return strings.HasPrefix(path, prefix) && regexp.MustCompile(`^[a-z0-9-]{1,24}$`).MatchString(strings.TrimPrefix(path, prefix))
}

func consoleCompareAPI(r *http.Request, s *store.Store, now time.Time) (any, error, int) {
	var value any
	var err error
	switch r.URL.Path {
	case "/api/compare":
		value, err = consoleCompareList(r.Context(), s, now)
	case "/api/compare/candidates":
		value, err = consoleCompareCandidates(r.Context(), s, r.URL.Query())
	default:
		value, err = consoleCompareReport(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/compare/report/"), now)
	}
	return value, err, consoleErrorCode(err)
}

func consoleCompareList(ctx context.Context, s *store.Store, now time.Time) (consoleRow, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, goal := range goals {
		if !strings.HasPrefix(goal.ID, "theora-compare-") {
			continue
		}
		report, err := consoleCompareReport(ctx, s, strings.TrimPrefix(goal.ID, "theora-compare-"), now)
		if err != nil {
			return nil, err
		}
		summary := []consoleRow{}
		for _, arm := range report["summary"].([]compareSummary) {
			summary = append(summary, consoleRow{"arm": arm.Arm, "n": arm.N, "passed": arm.Passed})
		}
		rows = append(rows, consoleRow{"id": report["id"], "goal": goal.ID, "title": goal.Title, "created_at": report["created_at"], "arms": report["arms"], "pairs": report["pairs_total"], "tasks": report["tasks"], "summary": summary})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["created_at"].(time.Time).After(rows[j]["created_at"].(time.Time)) })
	return consoleRow{"compares": rows}, nil
}

func consoleCompareCandidates(ctx context.Context, s *store.Store, query url.Values) (consoleRow, error) {
	page := 1
	if text := query.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
		page = n
	}
	_, rows, tasks, err := consoleTasks(ctx, s)
	if err != nil {
		return nil, err
	}
	candidates := map[string]bool{}
	for _, task := range tasks {
		if task.Status != graph.Done {
			continue
		}
		_, _, err := compareOriginal(ctx, s, task)
		var invalid *compareInputError
		if errors.As(err, &invalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		candidates[task.GoalID+"/"+task.ID] = true
	}
	selected := []consoleRow{}
	q := strings.ToLower(query.Get("q"))
	for _, row := range rows {
		source := row["goal"].(string) + "/" + row["id"].(string)
		text := fmt.Sprint(row["goal"], " ", row["id"], " ", row["title"], " ", row["spec"])
		if candidates[source] && strings.Contains(strings.ToLower(text), q) {
			selected = append(selected, row)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool { return selected[i]["updated_at"].(string) > selected[j]["updated_at"].(string) })
	total, start := len(selected), len(selected)
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	result, err := compareCandidatePage(ctx, s, selected[start:min(start+50, total)])
	return consoleRow{"rows": result, "total": total, "page": page}, err
}

func compareCandidatePage(ctx context.Context, s *store.Store, rows []consoleRow) ([]consoleRow, error) {
	result := []consoleRow{}
	for _, row := range rows {
		ref := graph.TaskRef{GoalID: row["goal"].(string), ID: row["id"].(string)}
		runs, err := s.Runs(ctx, ref, nil)
		if err != nil {
			return nil, err
		}
		var at time.Time
		for _, run := range runs {
			if run.Stage == "merge" && run.Status == "succeeded" {
				at = run.FinishedAt
			}
		}
		result = append(result, consoleRow{"goal": row["goal"], "goal_seq": row["goal_seq"], "id": row["id"], "seq": row["seq"], "title": row["title"], "touches": len(row["touches"].([]string)), "merged_at": at})
	}
	return result, nil
}

func (c *consoleControl) addConsoleGoal(ctx context.Context, path string, data []byte, s *store.Store) (consoleRow, int, error) {
	if path == "/compare/add" {
		return c.compareAdd(ctx, data, s)
	}
	return c.goal(ctx, data, s)
}

func (c *consoleControl) compareAdd(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var plan comparePlan
	if err := decodeConsole(data, &plan); err != nil {
		return nil, 400, err
	}
	cfg, err := config.Load(filepath.Join(c.project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, 500, err
	}
	var catalogErr error
	catalog := func(role config.Role) (map[string]int, error) {
		windows := map[string]int{}
		seen := map[string]bool{}
		for _, entry := range role.Entries() {
			if seen[entry.Provider] {
				continue
			}
			seen[entry.Provider] = true
			list, err := c.queryModels(ctx, entry.Provider)
			if err != nil {
				catalogErr = err
				return nil, err
			}
			for model, window := range list.Catalog {
				windows[model] = window
			}
		}
		return windows, nil
	}
	c.modelMu.Lock()
	code, err := addComparePlan(ctx, s, plan, data, cfg, io.Discard, c.wake, catalog, slog.Default())
	c.modelMu.Unlock()
	if err != nil {
		return nil, compareAddCode(code, err, catalogErr), err
	}
	return consoleRow{"goal": "theora-compare-" + plan.ID, "pairs": len(plan.Tasks), "tasks": len(plan.Tasks) * len(plan.Arms)}, 200, nil
}

func compareAddCode(code int, err, catalogErr error) int {
	var duplicate *compareIDError
	var constraint interface{ Code() int }
	if errors.As(err, &duplicate) {
		return 409
	}
	if errors.As(err, &constraint) && (constraint.Code() == 1555 || constraint.Code() == 2067) {
		return 409
	}
	if catalogErr != nil {
		return 502
	}
	if code == 2 {
		return 400
	}
	return 500
}
