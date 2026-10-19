package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func caseConsoleProjectData(t *testing.T) {
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedProjectBoard(t, s, i+1)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: a}})

	writeTestFile(t, filepath.Join(b, ".theora", "data", "run.state"), "invalid")
	writeTestFile(t, filepath.Join(b, ".theora", "config", "theora.json"), "invalid")
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.state"), `{"auth_paused":{"provider":"codex"}}`)
	before := consoleGet(t, sa, a, "/api/snapshot")
	var d struct {
		consoleProjectData
		Engine, Control, Inbox, Judge json.RawMessage
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if d.Partial || !reflect.DeepEqual([]int{len(d.Projects), len(d.Tasks), len(d.Goals), len(d.GraphSources), len(d.GoalTasks)}, []int{2, 4, 6, 2, 14}) {
		t.Fatalf("combined view: %+v", d)
	}
	if d.Engine != nil || d.Control != nil || d.Inbox != nil || d.Judge != nil {
		t.Fatal("operational state leaked into read view")
	}
	if !reflect.DeepEqual(d.Counts, map[string]int{"ready": 1, "pending": 3, "blocked": 0, "running": 0, "done": 4}) {
		t.Fatal(d.Counts)
	}
	checkProjectBoardSources(t, d.consoleProjectData)
	checkProjectBoardFilter(t, sa, a, d.Projects[1].ID)
	checkProjectClosedDone(t, sa, a)
	if after := consoleGet(t, sa, a, "/api/snapshot"); after != before {
		t.Fatal("multi-project reads changed the original snapshot")
	}
	checkProjectBoardUnpaged(t, sa, a)
	checkProjectDataFailures(t, home, a, b, sa)
}

func checkProjectBoardFilter(t *testing.T, sa *store.Store, a, id string) {
	var filtered consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board?project="+id+"&q=needle-board"), &filtered)
	if len(filtered.Tasks) != 1 || filtered.Tasks[0]["project"] != id || filtered.Counts["done"] != 0 || len(filtered.Goals) != 1 || len(filtered.GraphSources) != 1 {
		t.Fatalf("project/search filter: %+v", filtered)
	}
	graphRows := filtered.GraphSources[0]["graph_tasks"].([]any)
	if len(graphRows) != 1 || graphRows[0].(map[string]any)["goal"] != "old" {
		t.Fatal("search lost direct cross-Goal source", filtered.GraphSources)
	}
}

func checkProjectBoardSources(t *testing.T, d consoleProjectData) {
	for i, source := range d.Projects {
		if source.Error != "" || source.Counts["done"] != 2 || source.Counts["ready"]+source.Counts["pending"] != 2 {
			t.Fatal(source)
		}
		row := d.Tasks[i*2]
		if row["project"] != source.ID || row["goal"] != "g" || row["id"] != "t" || row["depth"] != float64(1) {
			t.Fatalf("task source/depth: %+v", row)
		}
		checkProjectGraph(t, d.GraphSources[i], source.ID)
		checkProjectGoalOrigins(t, d.Goals, source.ID)
	}
}

func checkProjectBoardUnpaged(t *testing.T, s *store.Store, project string) {
	tasks := []graph.Task{}
	for i := 0; i < 60; i++ {
		tasks = append(tasks, graph.Task{GoalID: "large", ID: fmt.Sprintf("t%02d", i), Title: "unpaged", Status: graph.ReadyStatus})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "large", Title: "Large"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	var d consoleProjectData
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-board?q=unpaged"), &d)
	if len(d.Tasks) != 60 || d.Counts["ready"] != 60 {
		t.Fatal("board was paginated", d)
	}
	graphTasks := d.GraphSources[0]["tasks"].([]any)
	if len(graphTasks) != 60 {
		t.Fatal("graph was paginated", d.GraphSources)
	}
	if _, err := s.CloseGoal(context.Background(), "large", "fixture complete", "human"); err != nil {
		t.Fatal(err)
	}
}

func checkProjectClosedDone(t *testing.T, sa *store.Store, a string) {
	var done struct {
		Rows    []consoleRow
		Total   int
		Partial bool
		Options []consoleRow `json:"goal_options"`
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks&q=closed"), &done)
	if done.Total != 2 || len(done.Rows) != 2 || done.Partial {
		t.Fatal(done)
	}
	for _, row := range done.Rows {
		if row["closed"] != true || row["attempt"] != float64(1) || row["merged_commit"] != "commit" {
			t.Fatal(row)
		}
	}
	if len(done.Options) != 2 || done.Options[0]["count"] != float64(1) || done.Options[0]["label"] != filepath.Base(a)+" · G-6 | Same Goal" {
		t.Fatal("search-scoped Goal options", done.Options)
	}
	source := done.Rows[0]["project"].(string)
	for _, tc := range []struct {
		query          string
		total, options int
	}{
		{"goal=" + source + "/g&goal=" + source + "/closed", 2, 4},
		{"goal=" + source + "/closed&goal=" + source + "/closed", 1, 4},
		{"goal=" + source + "/closed&q=finished", 0, 2},
		{"goal=" + source + "/gone", 0, 4},
		{"goal=" + source + "/g&project=" + source, 1, 2},
	} {
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks&"+tc.query), &done)
		if !reflect.DeepEqual([]int{done.Total, len(done.Rows), len(done.Options)}, []int{tc.total, tc.total, tc.options}) {
			t.Fatalf("Goal selection %s: %+v", tc.query, done)
		}
		for _, row := range done.Rows {
			if row["project"] != source {
				t.Fatal("same Goal ID crossed sources", row)
			}
		}
	}
}

func checkProjectDataFailures(t *testing.T, home, a, b string, sa *store.Store) {
	missing := filepath.Join(t.TempDir(), "missing")
	if err := os.Mkdir(missing, 0700); err != nil {
		t.Fatal(err)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: missing}})
	var d consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if !d.Partial || len(d.Projects) != 3 || d.Projects[2].Error == "" || len(d.Tasks) != 4 || d.Counts["done"] != 4 {
		t.Fatalf("failed external DB not exposed: %+v", d)
	}
	var list struct {
		Projects      []consoleProjectSource
		Partial       bool
		RegistryError string `json:"registry_error"`
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	if !list.Partial || len(list.Projects) != 3 || list.Projects[2].Error == "" {
		t.Fatal(list)
	}
	checkProjectPartialDone(t, a, sa)
	checkProjectProjectionFailure(t, a, b, sa)
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	if !list.Partial || list.RegistryError == "" || len(list.Projects) != 1 {
		t.Fatal(list)
	}
	checkProjectQueryErrors(t, a, b, sa)
}

func checkProjectGoalOrigins(t *testing.T, goals []consoleRow, id string) {
	count := 0
	for _, goal := range goals {
		if goal["project"] == id {
			count++
			if goal["title"] != "Same Goal" {
				t.Fatal(goal)
			}
		}
	}
	if count != 3 {
		t.Fatalf("Goal provenance %s: %d", id, count)
	}
}

func checkProjectGraph(t *testing.T, graphSource consoleRow, id string) {
	if graphSource["project"] != id {
		t.Fatal(graphSource)
	}
	graphRows := graphSource["graph_tasks"].([]any)
	if len(graphRows) != 2 {
		t.Fatal(graphSource)
	}
	for _, raw := range graphRows {
		item := raw.(map[string]any)
		if item["project"] != id || item["id"] == "t" && item["goal"] == "g" {
			t.Fatal("mixed graph source", item)
		}
	}
}

func checkProjectPartialDone(t *testing.T, a string, sa *store.Store) {
	var done struct {
		Partial bool
		Total   int
		Rows    []consoleRow
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-done?view=tasks"), &done)
	if !done.Partial || done.Total != 4 || len(done.Rows) != 4 {
		t.Fatal(done)
	}
	source, all := done.Rows[0]["project"].(string), []consoleRow{}
	for i := 0; i < 115; i++ {
		goal, seq := fmt.Sprintf("g%02d", i), i+1
		if i >= 60 {
			goal, seq = "bulk", 61
		}
		all = append(all, consoleRow{"project": source, "project_name": "Source", "goal": goal, "goal_title": "Title", "goal_seq": seq, "seq": i + 1, "title": "Task", "attempt": 1, "updated_at": "2026-01-01T00:00:00Z"})
	}
	for _, tc := range []struct {
		view               string
		page, total, count int
		selected           []string
	}{
		{"tasks", 2, 55, 5, []string{source + "/bulk"}},
		{"goals", 1, 2, 2, []string{source + "/bulk", source + "/g59"}},
		{"goals", 2, 61, 11, nil},
	} {
		page := consoleProjectDonePage(consoleProjectData{Done: all}, url.Values{"view": {tc.view}, "page": {fmt.Sprint(tc.page)}, "sort": {"goal"}, "goal": tc.selected})
		items := page["rows"].([]consoleRow)
		if tc.view == "goals" {
			items = page["groups"].([]consoleRow)
		}
		options := page["goal_options"].([]consoleRow)
		if !reflect.DeepEqual([]any{page["total"], len(items), len(options), options[60]["count"]}, []any{tc.total, tc.count, 61, 55}) {
			t.Fatalf("filter before sort/page, global options: %+v", page)
		}
		if tc.view == "goals" && len(tc.selected) > 0 {
			if !reflect.DeepEqual([]any{items[0]["goal"], items[1]["count"], len(items[1]["rows"].([]consoleRow))}, []any{"g59", 55, 55}) {
				t.Fatal("Goal selection lost whole groups or numeric order", items)
			}
		}
	}
}

func checkProjectProjectionFailure(t *testing.T, a, b string, sa *store.Store) {
	var d consoleProjectData

	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE tasks SET touches='invalid' WHERE goal_id='g' AND id='t'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	if !d.Partial || d.Projects[1].Error == "" || len(d.Tasks) != 2 || d.Counts["done"] != 2 {
		t.Fatal(d)
	}
}

func checkProjectQueryErrors(t *testing.T, a, b string, sa *store.Store) {
	for _, path := range []string{
		"/api/project-board?project=" + url.QueryEscape(b),
		"/api/project-board?q=a&q=b", "/api/project-board?other=x", "/api/project-board?page=1",
		"/api/project-done?page=0", "/api/project-done?page=x", "/api/project-done?sort=bad",
		"/api/project-board?goal=source/g", "/api/project-done?goal=", "/api/project-done?goal=g",
		"/api/project-done?goal=/g", "/api/project-done?goal=source/", "/api/project-done?goal=source/g/x",
		"/api/project-done?goal=source/g&goal=bad", "/api/project-done?q=a&q=b",
		"/api/project-done?project=unknown", "/api/projects?project=a&project=b",
		"/api/project-board?q=%zz", "/api/project-done?page=9999999999999999999999999",
	} {
		r := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
		out := httptest.NewRecorder()
		uiHandler(sa, a, "127.0.0.1:1234", "127.0.0.1:1").ServeHTTP(out, r)
		if out.Code != 400 {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
	}
}

func decodeProjectJSON(t *testing.T, text string, target any) {
	if err := json.Unmarshal([]byte(text), target); err != nil {
		t.Fatal(err, text)
	}
}

func finishProjectTask(t *testing.T, s *store.Store, goal, id string, at time.Time) {
	ref := graph.TaskRef{GoalID: goal, ID: id}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		task, err := s.Task(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(context.Background(), ref, tr, at); err != nil {
			t.Fatal(err)
		}
	}
}

func seedProjectBoard(t *testing.T, s *store.Store, variant int) {
	ctx := context.Background()
	for _, goal := range []string{"old", "g", "closed"} {
		tasks := []graph.Task{{GoalID: goal, ID: "t", Title: "Task", Spec: "spec", Status: graph.ReadyStatus}}
		var edges []graph.Edge
		if goal == "g" {
			tasks[0].Title = "Same Task needle-board"
			tasks = append(tasks, graph.Task{GoalID: goal, ID: "done", Title: "finished", Status: graph.ReadyStatus})
			edges = []graph.Edge{{GoalID: "g", FromGoal: "old", From: "t", To: "t"}}
			if variant == 2 {
				tasks[0].Status = graph.Pending
			}
		}
		if goal == "closed" {
			tasks = append(tasks, graph.Task{GoalID: goal, ID: "left", Title: "remaining", Status: graph.ReadyStatus})
		}
		if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: "Same Goal"}, tasks, edges); err != nil {
			t.Fatal(err)
		}
		if goal != "old" {
			id := "t"
			if goal == "g" {
				id = "done"
			}
			finishProjectTask(t, s, goal, id, time.Date(2026, 1, variant, 10, 0, 0, 0, time.UTC))
		}
	}
	if _, err := s.CloseGoal(ctx, "old", "closed source", "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "closed", "remaining work", "human"); err != nil {
		t.Fatal(err)
	}
}
