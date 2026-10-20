package main

import (
	"context"
	"encoding/json"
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
	lists, err := validateComparePlan(plan, cfg)
	if err != nil {
		return nil, 400, err
	}
	for name, list := range lists {
		entries := list.Entries()
		for i, entry := range entries {
			if !containsAccount(cfg.Models.Shown, entry.Provider+":"+entry.Model) {
				return nil, 400, errors.New("목록에 없는 모델입니다")
			}
			if err := checkDesignModel(entry, consoleRoleLists(cfg.Roles), cfg.Models); err != nil {
				return nil, 400, err
			}
			if entry.ContextTokens == 0 {
				entries[i].ContextTokens = designWindow(entry, consoleRoleLists(cfg.Roles), consoleSavedCatalog(cfg.Models, entry.Provider))
			}
		}
		// Give each provider's entry its own window before role-list resolution.
		plan.Arms[name], err = json.Marshal(entries)
		if err != nil {
			return nil, 500, err
		}
	}
	catalog := func(config.Role) (map[string]map[string]int, error) { return nil, nil }
	code, err := addComparePlan(ctx, s, plan, data, cfg, io.Discard, c.wake, catalog, slog.Default())
	if err != nil {
		return nil, compareAddCode(code, err), err
	}
	return consoleRow{"goal": "theora-compare-" + plan.ID, "pairs": len(plan.Tasks), "tasks": len(plan.Tasks) * len(plan.Arms)}, 200, nil
}

func compareAddCode(code int, err error) int {
	var duplicate *compareIDError
	var constraint interface{ Code() int }
	if errors.As(err, &duplicate) {
		return 409
	}
	if errors.As(err, &constraint) && (constraint.Code() == 1555 || constraint.Code() == 2067) {
		return 409
	}
	if code == 2 {
		return 400
	}
	return 500
}
