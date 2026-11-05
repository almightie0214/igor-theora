package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkConsoleSearch(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	number := seedConsoleSearch(t, sa)
	compareEqual(t, seedConsoleSearch(t, sb), number)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}, {Path: a, Name: "Alpha"}})
	sources := consoleProjectSources(a).Sources
	compareEqual(t, []string{sources[0].Name, sources[1].Name}, []string{"Alpha", "Beta"})
	beforeA, beforeB := searchDatabaseText(t, a), searchDatabaseText(t, b)
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	for _, tc := range []struct {
		q       string
		project string
		only    string
		ids     []string
	}{
		{q: "Same Task", ids: []string{"same", "later"}},
		{q: "First Goal", ids: []string{"same", "body", "number", "decoy", "goal-review"}},
		{q: "next Next Goal", ids: []string{"later"}},
		{q: "decoy", ids: []string{"decoy"}},
		{q: "Alpha next", only: sources[0].ID, ids: []string{"later"}},
		{q: "본문전용", ids: []string{"body"}},
		{q: "mIxEd", ids: []string{"body"}},
		{q: "|ος|", ids: []string{"body"}},
		{q: "|ΟΣ|", ids: []string{"body"}},
		{q: "|ΚΣ|", ids: []string{"body"}},
		{q: "|οσ|", ids: []string{}},
		{q: "|οσα|", ids: []string{"body"}},
		{q: "|ός́|", ids: []string{"body"}},
		{q: "|όσ́α|", ids: []string{"body"}},
		{q: "|a'ς'|", ids: []string{"body"}},
		{q: "|a'σ'a|", ids: []string{"body"}},
		{q: "|σ|", ids: []string{"body"}},
		{q: "|i\u0307|", ids: []string{"body"}},
		{q: "|İ|", ids: []string{"body"}},
		{q: "|i|", ids: []string{"decoy"}},
		{q: fmt.Sprintf("T-%d", number), ids: []string{"number"}},
		{q: fmt.Sprintf("T-%d | OnlyNumber", number), ids: []string{"number"}},
		{q: "100%", ids: []string{"body"}},
		{q: "under_score", ids: []string{"body"}},
		{q: "'quote'", ids: []string{"body"}},
		{q: "  ", ids: []string{"body"}},
		{q: " two  gaps ", ids: []string{"body"}},
		{q: "' OR 1=1 --", ids: []string{}},
		{q: "absent-search-term", ids: []string{}},
		{q: "Same Task", project: sources[1].ID, ids: []string{"same", "later"}},
	} {
		t.Run(tc.q+tc.project, func(t *testing.T) {
			query := url.Values{"q": {tc.q}, "project": {tc.project}}
			out := decisionRequest(h, "GET", "/api/project-search?"+query.Encode(), "localhost:1234", nil)
			data := searchResponse(t, out)
			want := []any{}
			for _, source := range sources {
				if (tc.project == "" || tc.project == source.ID) && (tc.only == "" || tc.only == source.ID) {
					want = append(want, searchKeys(source.ID, tc.ids...)...)
				}
			}
			compareEqual(t, searchMatchKeys(data), want)
			compareEqual(t, []any{data["q"], data["partial"], data["registry_error"]}, []any{tc.q, false, ""})
			compareEqual(t, len(data["projects"].([]any)), 2)
			compareEqual(t, out.Header().Get("Cache-Control"), "no-store")
		})
	}
	checkSearchQueryErrors(t, h, b, sources[0].ID)
	compareEqual(t, searchDatabaseText(t, a), beforeA)
	compareEqual(t, searchDatabaseText(t, b), beforeB)
	checkSearchNumberFallback(t, h, b, sources[1].ID)
	t.Run("FinishedHeads", checkSearchFinishedHeads)
	t.Run("Failures", checkSearchFailures)
	t.Run("Canceled", checkSearchCanceled)
}

func seedConsoleSearch(t *testing.T, s *store.Store) int {
	tasks := []graph.Task{
		{GoalID: "g", ID: "same", Title: "Same Task", Status: graph.ReadyStatus},
		{GoalID: "g", ID: "body", Title: "Different", Spec: "본문전용 MiXeD 100% under_score 'quote' two  gaps SECRET-BODY |ΟΣ| |κς| |ΟΣΑ| |ΌΣ́| |ΌΣ́Α| |A'Σ'| |A'Σ'A| |Σ| |İ|", Touches: []string{"secret-path.go"}, Status: graph.ReadyStatus},
		{GoalID: "g", ID: "number", Title: "OnlyNumber", Status: graph.ReadyStatus},
		{GoalID: "g", ID: "decoy", Title: "100X underXscore quote", Spec: "|i|", Status: graph.ReadyStatus},
	}
	compareEqual(t, s.AddGoal(t.Context(), graph.Goal{ID: "g", Title: "First Goal"}, tasks, nil), nil)
	compareEqual(t, s.AddGoal(t.Context(), graph.Goal{ID: "next", Title: "Next Goal"}, []graph.Task{{GoalID: "next", ID: "later", Title: "Same Task", Status: graph.ReadyStatus}}, nil), nil)
	number, err := s.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "number"})
	compareEqual(t, err, nil)
	return number.Seq
}

func searchMatchKeys(data map[string]any) []any {
	keys := []any{}
	for _, raw := range data["matches"].([]any) {
		row := raw.(map[string]any)
		keys = append(keys, map[string]any{"project": row["project"], "goal": row["goal"], "id": row["id"]})
	}
	return keys
}

func searchKeys(project string, ids ...string) []any {
	keys := []any{}
	for _, id := range ids {
		goal := "g"
		if id == "later" {
			goal = "next"
		}
		keys = append(keys, map[string]any{"project": project, "goal": goal, "id": id})
	}
	return keys
}

func searchResponse(t *testing.T, out *httptest.ResponseRecorder) map[string]any {
	if out.Code != http.StatusOK {
		t.Fatalf("search status: %d %s", out.Code, out.Body)
	}
	var data map[string]any
	compareEqual(t, json.Unmarshal(out.Body.Bytes(), &data), nil)
	keys := []string{}
	for key := range data {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	compareEqual(t, keys, []string{"goals", "matches", "partial", "projects", "q", "registry_error"})
	matches, ok := data["matches"].([]any)
	if !ok {
		t.Fatalf("matches is not an array: %#v", data["matches"])
	}
	seen := map[string]bool{}
	for _, raw := range matches {
		row := raw.(map[string]any)
		for _, field := range []string{"title", "status"} {
			if text, ok := row[field].(string); !ok || text == "" {
				t.Fatalf("missing list field %s: %#v", field, row)
			}
		}
		if _, ok := row["seq"].(float64); !ok {
			t.Fatalf("missing task number: %#v", row)
		}
		for _, field := range []string{"project", "goal", "id"} {
			text, ok := row[field].(string)
			if !ok || text == "" {
				t.Fatalf("missing key %s: %#v", field, row)
			}
		}
		key := fmt.Sprint(row["project"], "/", row["goal"], "/", row["id"])
		compareEqual(t, seen[key], false)
		seen[key] = true
	}
	checkSearchHeadScope(t, data)
	for _, secret := range []string{"SECRET-BODY", "secret-path.go", `"spec":`, `"touches":`} {
		if strings.Contains(out.Body.String(), secret) {
			t.Fatalf("search sent source text %q", secret)
		}
	}
	return data
}

func checkSearchHeadScope(t *testing.T, data map[string]any) {
	t.Helper()
	want, got := map[string]bool{}, map[string]bool{}
	for _, raw := range data["matches"].([]any) {
		row := raw.(map[string]any)
		want[fmt.Sprint(row["project"], "/", row["goal"])] = true
	}
	goals, ok := data["goals"].([]any)
	if !ok {
		t.Fatalf("goals is not an array: %#v", data["goals"])
	}
	for _, raw := range goals {
		goal := raw.(map[string]any)
		key := fmt.Sprint(goal["project"], "/", goal["id"])
		compareEqual(t, got[key], false)
		got[key] = true
		_, summary := goal["summary"]
		compareEqual(t, summary, false)
		compareEqual(t, goal["project_name"] != nil, true)
	}
	compareEqual(t, got, want)
}

func checkSearchFinishedHeads(t *testing.T) {
	home := projectHome(t)
	a, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a, Name: "Search source"}})
	for _, id := range []string{"finished", "unmatched"} {
		compareEqual(t, s.AddGoal(t.Context(), graph.Goal{ID: id, Title: "Goal " + id, Summary: "private summary"}, []graph.Task{
			{GoalID: id, ID: "one", Title: "unique-" + id, Status: graph.ReadyStatus},
		}, nil), nil)
		ref := graph.TaskRef{GoalID: id, ID: "one"}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	}
	h := uiHandler(s, a, "127.0.0.1:1234", "127.0.0.1:1")
	data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?q=unique-finished", "localhost:1234", nil))
	compareEqual(t, len(data["matches"].([]any)), 1)
	goals := data["goals"].([]any)
	compareEqual(t, len(goals), 1)
	goal := goals[0].(map[string]any)
	stored, err := s.Goal(t.Context(), "finished")
	compareEqual(t, err, nil)
	compareEqual(t, []any{goal["id"], goal["seq"], goal["title"], goal["status"], goal["done"], goal["total"]}, []any{"finished", float64(stored.Seq), "Goal finished", "done", float64(1), float64(1)})
	// Search projection must not mutate the summary-bearing headers used by other readers.
	var board consoleProjectData
	decodeProjectJSON(t, consoleGet(t, s, a, "/api/project-board?project="+consoleProjectSources(a).Sources[0].ID+"&finished=1&summary=1"), &board)
	var summary any
	for _, head := range board.Goals {
		if head["id"] == "finished" {
			summary = head["summary"]
		}
	}
	compareEqual(t, summary, "private summary")
}

func checkSearchQueryErrors(t *testing.T, h http.Handler, path, id string) {
	for _, query := range []string{
		"", "q=", "q=a&q=b", "q=a&project=" + id + "&project=" + id,
		"q=a&unknown=x", "q=a&page=1", "q=a&goal=g", "q=%zz", "q=a&project=%zz", "q=%ff", "q=a;project=b",
		"q=a&project=not-registered", "q=a&project=" + url.QueryEscape(path),
	} {
		out := decisionRequest(h, "GET", "/api/project-search?"+query, "localhost:1234", nil)
		compareEqual(t, []any{query, out.Code}, []any{query, 400})
		var data map[string]any
		compareEqual(t, json.Unmarshal(out.Body.Bytes(), &data), nil)
		compareEqual(t, len(data), 1)
		compareEqual(t, data["error"] != nil, true)
	}
	for _, tc := range []struct {
		method, host string
		code         int
	}{{"POST", "localhost:1234", 405}, {"GET", "foreign.invalid", 403}} {
		out := decisionRequest(h, tc.method, "/api/project-search?q=a", tc.host, nil)
		compareEqual(t, out.Code, tc.code)
	}
}

func checkSearchFailures(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	seedConsoleSearch(t, sa)
	seedConsoleSearch(t, sb)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: a}})
	sources := consoleProjectSources(a).Sources
	h := uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1")
	for n, project := range []string{b, a} {
		searchFixtureTouches(t, project, "invalid")
		beforeA, beforeB := searchDatabaseText(t, a), searchDatabaseText(t, b)
		data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?q=본문전용", "localhost:1234", nil))
		want := []any{}
		if n == 0 {
			want = searchKeys(sources[0].ID, "body")
		}
		compareEqual(t, searchMatchKeys(data), want)
		compareEqual(t, data["partial"], true)
		projects := data["projects"].([]any)
		compareEqual(t, len(projects), 2)
		compareEqual(t, projects[1].(map[string]any)["error"] != nil, true)
		compareEqual(t, projects[0].(map[string]any)["error"] != nil, n == 1)
		compareEqual(t, searchDatabaseText(t, a), beforeA)
		compareEqual(t, searchDatabaseText(t, b), beforeB)
	}
	searchFixtureTouches(t, a, `["secret-path.go"]`)
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
	before := searchDatabaseText(t, a)
	data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?q=본문전용", "localhost:1234", nil))
	compareEqual(t, searchMatchKeys(data), searchKeys(sources[0].ID, "body"))
	compareEqual(t, data["partial"], true)
	compareEqual(t, data["registry_error"] != "", true)
	compareEqual(t, len(data["projects"].([]any)), 1)
	compareEqual(t, searchDatabaseText(t, a), before)
}

func checkSearchNumberFallback(t *testing.T, h http.Handler, project, source string) {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	_, err = db.ExecContext(t.Context(), "UPDATE tasks SET seq=0 WHERE goal_id='g' AND id='number'")
	compareEqual(t, err, nil)
	compareEqual(t, db.Close(), nil)
	before := searchDatabaseText(t, project)
	for _, tc := range []struct {
		q   string
		ids []string
	}{{"number | OnlyNumber", []string{"number"}}, {"T-0", nil}} {
		query := url.Values{"q": {tc.q}, "project": {source}}
		data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?"+query.Encode(), "localhost:1234", nil))
		compareEqual(t, searchMatchKeys(data), searchKeys(source, tc.ids...))
		compareEqual(t, data["partial"], false)
	}
	compareEqual(t, searchDatabaseText(t, project), before)
}

func searchFixtureTouches(t *testing.T, project, value string) {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	defer db.Close()
	_, err = db.ExecContext(t.Context(), "UPDATE tasks SET touches=? WHERE id='body'", value)
	compareEqual(t, err, nil)
}

func searchDatabaseText(t *testing.T, project string) string {
	db, err := sql.Open("sqlite", filepath.Join(project, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	compareEqual(t, err, nil)
	queries := []string{"SELECT type,name,COALESCE(sql,'') FROM sqlite_master ORDER BY type,name"}
	for rows.Next() {
		var name string
		compareEqual(t, rows.Scan(&name), nil)
		queries = append(queries, fmt.Sprintf("SELECT * FROM %q ORDER BY rowid", name))
	}
	compareEqual(t, rows.Err(), nil)
	compareEqual(t, rows.Close(), nil)
	return decisionSQL(t, project, queries)
}

func checkSearchCanceled(t *testing.T) {
	home := projectHome(t)
	project, s := projectStore(t)
	other, sb := projectStore(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	seedHistoryLast(t, ctx, s, "only")
	seedHistoryLast(t, ctx, sb, "only")
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: project}, {Path: other}})
	h := uiHandler(s, project, "127.0.0.1:1234", "127.0.0.1:1")
	before, beforeOther := searchDatabaseText(t, project), searchDatabaseText(t, other)
	already, stop := context.WithCancel(ctx)
	stop()
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/project-search?q=visible-work", nil).WithContext(already))
	checkSearchCancelResponse(t, out)
	compareEqual(t, searchDatabaseText(t, project), before)
	compareEqual(t, searchDatabaseText(t, other), beforeOther)
	path := filepath.Join(other, ".theora", "data", "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	compareEqual(t, err, nil)
	defer db.Close()
	requestCtx, endRequest := context.WithCancel(ctx)
	defer endRequest()
	armed, entered, release := historyReadBarrier(t, requestCtx, db, path)
	beforeOther = searchDatabaseText(t, other)
	armed <- struct{}{}
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/project-search?q=visible-work", nil).WithContext(requestCtx))
		result <- out
	}()
	joined := false
	defer func() {
		endRequest()
		if !joined {
			awaitSignal(t, result)
		}
	}()
	defer close(release)
	select {
	case <-entered:
	case out := <-result:
		joined = true
		t.Fatalf("search did not enter SQL read: %d %s", out.Code, out.Body)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	endRequest()
	select {
	case out := <-result:
		joined = true
		checkSearchCancelResponse(t, out)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	compareEqual(t, searchDatabaseText(t, project), before)
	compareEqual(t, searchDatabaseText(t, other), beforeOther)
	data := searchResponse(t, decisionRequest(h, "GET", "/api/project-search?q=visible-work", "localhost:1234", nil))
	compareEqual(t, data["partial"], false)
	compareEqual(t, len(data["matches"].([]any)), 2)
}

func checkSearchCancelResponse(t *testing.T, out *httptest.ResponseRecorder) {
	compareEqual(t, out.Code, 500)
	var data map[string]any
	compareEqual(t, json.Unmarshal(out.Body.Bytes(), &data), nil)
	compareEqual(t, len(data), 1)
	compareEqual(t, data["error"] != nil, true)
}
