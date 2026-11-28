package main

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDoneRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/done", method: http.MethodGet, shell: true},
		{path: "/api/done", method: http.MethodGet, api: func(r *http.Request, s *store.Store, project string) (any, error, int) {
			return consoleScopedProjectAPI(r, s, project, func(r *http.Request, s *store.Store, project string) (any, error) {
				return consoleDone(r.Context(), s, project, r.URL.Query())
			})
		}},
	}
}

func consoleDone(ctx context.Context, s *store.Store, project string, query url.Values) (consoleRow, error) {
	page := 1
	if text := query.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return nil, consoleInvalid("page must be a positive integer")
		}
		page = n
	}
	_, tasks, _, err := consoleTasks(ctx, s, "")
	if err != nil {
		return nil, err
	}
	done := []consoleRow{}
	for _, task := range tasks {
		if task["status"] == graph.Done {
			done = append(done, task)
		}
	}
	q := consoleSearchLower(query.Get("q"))
	if q != "" {
		if err := consoleTaskSpecs(ctx, s, done); err != nil {
			return nil, err
		}
	}
	prefix := goalNumbers(project).prefix
	rows := []consoleRow{}
	for _, t := range done {
		if consoleSearchMatch(t, prefix, q) {
			rows = append(rows, t)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["updated_at"].(string) > rows[j]["updated_at"].(string) })
	total := len(rows)
	start := total
	if page <= total/50+1 {
		start = min((page-1)*50, total)
	}
	return consoleRow{"rows": consoleListRows(rows[start:min(start+50, total)]), "total": total, "page": page}, nil
}
