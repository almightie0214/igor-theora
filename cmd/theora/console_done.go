package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDoneRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/done", method: http.MethodGet, shell: true},
		{path: "/api/done", method: http.MethodGet, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			return consoleRouteResult(consoleDone(r.Context(), s, r.URL.Query()))
		}},
	}
}

func consoleDone(ctx context.Context, s *store.Store, query url.Values) (consoleRow, error) {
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
	q := strings.ToLower(query.Get("q"))
	if q != "" {
		if err := consoleTaskSpecs(ctx, s, done); err != nil {
			return nil, err
		}
	}
	rows := []consoleRow{}
	for _, t := range done {
		text := fmt.Sprint(t["goal"], " ", t["id"], " ", t["title"], " ", t["spec"])
		if strings.Contains(strings.ToLower(text), q) {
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
