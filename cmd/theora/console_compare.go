package main

import (
	"context"
	"errors"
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
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleCompareRoutes() []consoleRoute {
	api := func(r *http.Request, s *store.Store, project string) (any, error, int) {
		return consoleCompareAPI(r, s, project, time.Now())
	}
	return []consoleRoute{
		{path: "/compare", method: http.MethodGet, shell: true},
		{match: func(path string) bool { return compareReportPath(path, "/compare/report/") }, method: http.MethodGet, shell: true},
		{path: "/api/compare", method: http.MethodGet, api: api},
		{path: "/api/compare/candidates", method: http.MethodGet, api: api},
		{match: func(path string) bool { return compareReportPath(path, "/api/compare/report/") }, method: http.MethodGet, api: api},
	}
}

func consoleCompareWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/compare/add", true, true, consoleRouteBody{media: "application/json", limit: 64 * 1024},
		func(c *consoleControl, ctx context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.compareAdd(ctx, data, target)
		})}
}

func compareReportPath(path, prefix string) bool {
	return strings.HasPrefix(path, prefix) && regexp.MustCompile(`^[a-z0-9-]{1,24}$`).MatchString(strings.TrimPrefix(path, prefix))
}

func consoleCompareAPI(r *http.Request, s *store.Store, project string, now time.Time) (any, error, int) {
	return consoleScopedProjectAPI(r, s, project, func(r *http.Request, s *store.Store, project string) (any, error) {
		switch r.URL.Path {
		case "/api/compare":
			return consoleCompareList(r.Context(), s, now)
		case "/api/compare/candidates":
			return consoleCompareCandidates(r.Context(), s, project, r.URL.Query())
		default:
			return consoleCompareReport(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/compare/report/"), now)
		}
	})
}

func consoleCompareCandidates(ctx context.Context, s *store.Store, project string, query url.Values) (consoleRow, error) {
	page := 1
	if text := query.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
		page = n
	}
	_, rows, tasks, err := consoleTasks(ctx, s, "")
	if err != nil {
		return nil, err
	}
	candidates, err := consoleCompareEligible(ctx, s, tasks)
	if err != nil {
		return nil, err
	}
	eligible := []consoleRow{}
	for _, row := range rows {
		if candidates[row["goal"].(string)+"/"+row["id"].(string)] {
			eligible = append(eligible, row)
		}
	}
	q := consoleSearchLower(query.Get("q"))
	if q != "" {
		if err := consoleTaskSpecs(ctx, s, eligible); err != nil {
			return nil, err
		}
	}
	prefix := goalNumbers(project).prefix
	selected := []consoleRow{}
	for _, row := range eligible {
		if consoleSearchMatch(row, prefix, q) {
			selected = append(selected, row)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool { return selected[i]["updated_at"].(string) > selected[j]["updated_at"].(string) })
	total, start := len(selected), len(selected)
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	result, err := compareCandidatePage(ctx, s, selected[start:min(start+50, total)])
	return consoleRow{"rows": result, "total": total, "page": page, "without_tools": engine.CompareTools()}, err
}

func consoleCompareEligible(ctx context.Context, s *store.Store, tasks []graph.Task) (map[string]bool, error) {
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
	return candidates, nil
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

func (c *consoleControl) compareAdd(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	var plan comparePlan
	if err := decodeConsole(data, &plan); err != nil {
		return nil, 400, err
	}
	cfg, err := config.Load(filepath.Join(c.home, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, 500, err
	}
	lists, err := validateComparePlan(plan, cfg)
	if err != nil {
		return nil, 400, err
	}
	grader, err := compareRoleList(plan.Grader, cfg)
	if err != nil {
		return nil, 400, err
	}
	roles := []config.Role{grader}
	for _, arm := range lists {
		roles = append(roles, arm.Implementer)
		if arm.ReviewerSet {
			roles = append(roles, arm.Reviewer)
		}
	}
	for _, list := range roles {
		for _, entry := range list.Entries() {
			if !containsAccount(cfg.Models.Shown, entry.Provider+":"+entry.Model) {
				return nil, 400, errors.New(lang.Text(language, "목록에 없는 모델입니다"))
			}
			if err := checkDesignModel(entry, consoleRoleLists(cfg.Roles), cfg.Models); err != nil {
				return nil, 400, err
			}
		}
	}
	// Arm entries carry no window: each provider's saved capabilities decide it.
	catalog := func(role config.Role) (map[string]map[string]int, error) {
		catalogs := map[string]map[string]int{}
		for _, entry := range role.Entries() {
			catalogs[entry.Provider] = consoleSavedCatalog(cfg.Models, entry.Provider)
		}
		return catalogs, nil
	}
	// The compare Goal is stored in the requested project, so registration wakes that project, not the console's.
	registered := cfg
	registered.Project.Path = target.Path
	code, err := addComparePlan(ctx, target.Store, plan, data, registered, io.Discard, target.Wake, catalog, slog.Default())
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
