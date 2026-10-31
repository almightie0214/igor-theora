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
	"testing"
	"time"
)

func caseConsoleProjectData(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedProjectBoard(t, s, i+1)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Prefix: "OT"}, {Path: a, Prefix: "G"}})

	writeTestFile(t, filepath.Join(b, ".theora", "data", "run.state"), "invalid")
	writeTestFile(t, projectConfigPath(b), "invalid")
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.state"), `{"auth_paused":{"provider":"codex"}}`)
	before := consoleGet(t, sa, a, "/api/snapshot")
	var d struct {
		consoleProjectData
		Engine, Control, Inbox, Judge json.RawMessage
	}
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	compareEqual(t, []any{d.Partial, len(d.Projects), len(d.Tasks), len(d.Goals), len(d.GraphSources), len(d.GoalTasks)}, []any{false, 2, 4, 6, 2, 14})
	compareEqual(t, []json.RawMessage{d.Engine, d.Control, d.Inbox, d.Judge}, []json.RawMessage{nil, nil, nil, nil})
	compareEqual(t, d.Counts, map[string]int{"ready": 1, "pending": 3, "blocked": 0, "running": 0, "done": 4})
	checkProjectBoardSources(t, d.consoleProjectData)
	checkProjectBoardFilter(t, sa, a, d.Projects[1].ID)
	checkProjectClosedDone(t, sa, a)
	compareEqual(t, consoleGet(t, sa, a, "/api/snapshot"), before)
	checkProjectBoardUnpaged(t, sa, a)
	checkProjectDataFailures(t, home, a, b, sa)
	t.Run("GoalPrefix", checkProjectDonePrefix)
	t.Run("IssueCloseNumber", checkProjectIssueNumber)
	t.Run("HistoryCompletionRead", checkHistoryCompletionRead)
	t.Run("HistoryCompletionSummary", checkHistoryCompletionSummary)
	t.Run("ActiveHumanQuestions", checkProjectHumanQuestions)
	t.Run("Search", checkConsoleSearch)
}

func checkProjectHumanQuestions(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	questions := consoleHumanScope(t, sa, a)
	foreign := consoleHumanScope(t, sb, b)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b, Name: "Beta"}})
	designOK(t, sa.Tell(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"}, "first answer", "human"))
	sources := consoleProjectSources(a).Sources
	for growth := range 2 {
		if growth > 0 {
			consoleHumanNoise(t, sa)
		}
		var snapshot consoleData
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/snapshot"), &snapshot)
		compareEqual(t, snapshot.Project["id"], sources[0].ID)
		checkProjectHumanRows(t, snapshot.Tasks, "", []int64{questions[1]})
		var board consoleProjectData
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &board)
		compareEqual(t, board.Partial, false)
		checkProjectHumanRows(t, board.Tasks, sources[0].ID, []int64{questions[1]})
		checkProjectHumanRows(t, board.Tasks, sources[1].ID, foreign[:2])
		var projects consoleProjectData
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &projects)
		compareEqual(t, projects.Partial, false)
		compareEqual(t, len(projects.Projects), 2)
		for i, project := range projects.Projects {
			compareEqual(t, []any{project.ID, project.Error, project.Counts}, []any{sources[i].ID, "", board.Projects[i].Counts})
		}
		var usage struct{ Rows []consoleRow }
		decodeProjectJSON(t, consoleGet(t, sa, a, "/api/usage"), &usage)
		for _, row := range usage.Rows {
			want := float64(2)
			if row["id"] == "noise" {
				want = float64(13 + growth*12)
			}
			compareEqual(t, row["runs"], want)
		}
		compareEqual(t, len(usage.Rows), 2)
	}
}

func checkProjectHumanRows(t *testing.T, rows []consoleRow, source string, want []int64) {
	found, empty := false, false
	for _, row := range rows {
		if source != "" && row["project"] != source {
			continue
		}
		questions := row["human_questions"].([]any)
		if row["goal"] == "g" && row["id"] == "t" {
			found = true
			compareEqual(t, row["task_inputs_active"], true)
			compareEqual(t, len(questions), len(want))
			for i, seq := range want {
				question := questions[i].(map[string]any)
				compareEqual(t, []any{question["seq"], question["summary"], question["instruction"], question["reason"]}, []any{float64(seq), "choose path", "select this", "human only"})
			}
		}
		if row["goal"] == "noise" && row["id"] == "empty" {
			empty = true
			compareEqual(t, len(questions), 0)
			compareEqual(t, row["status"], "ready")
		}
	}
	compareEqual(t, []bool{found, empty}, []bool{true, true})
}

func checkProjectDonePrefix(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		prefix, label string
	}{
		{"", "G-4 | Title"},
		{"IT", "IT-4 | Title"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			home := projectHome(t)
			project, s := projectStore(t)
			other, _ := projectStore(t)
			entries := []projectEntry{{Name: "other", Path: other, Prefix: "OT"}}
			if tc.prefix != "" {
				entries = append(entries, projectEntry{Name: "target", Path: project, Prefix: tc.prefix})
			}
			writeConsoleSourceRegistry(t, home, entries)
			compareEqual(t, s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "Title"}, []graph.Task{{GoalID: "g", ID: "t", Title: "Task", Status: graph.ReadyStatus}}, nil), nil)
			finishProjectTask(t, s, "g", "t", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			var done struct {
				Options []consoleRow `json:"goal_options"`
			}
			decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-done"), &done)
			compareEqual(t, len(done.Options), 1)
			compareEqual(t, done.Options[0]["label"], tc.label)
		})
	}
}

func checkProjectIssueNumber(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "target", Path: a, Prefix: "IT"}, {Name: "other", Path: b, Prefix: "OT"}})
	ctx := contractContext(t)
	at := time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
	for _, s := range []*store.Store{sa, sb} {
		ref := seedTask(t, s)
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		run := seedRun(t, s, "merge", 1)
		if s == sa {
			compareEqual(t, s.AppendEvent(ctx, run, "note", `{"issue_close_failed":7}`, at), nil)
		}
		compareEqual(t, s.FinishRun(ctx, run, "succeeded", "", "", store.Usage{}, at), nil)
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	}
	for _, tc := range []struct {
		path  string
		count int
	}{{"/api/snapshot", 1}, {"/api/project-board", 2}} {
		var data struct {
			Goals []consoleRow
		}
		decodeProjectJSON(t, consoleGet(t, sa, a, tc.path), &data)
		count := 0
		for _, goal := range data.Goals {
			if goal["id"] != "g" {
				continue
			}
			want := float64(7)
			if goal["project_name"] == "other" {
				want = 0
			}
			compareEqual(t, goal["issue_close_failed"], want)
			count++
		}
		compareEqual(t, count, tc.count)
	}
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
	compareEqual(t, []any{done.Total, len(done.Rows), done.Partial}, []any{2, 2, false})
	for _, row := range done.Rows {
		compareEqual(t, []any{row["closed"], row["attempt"], row["merged_commit"]}, []any{true, float64(1), "commit"})
	}
	compareEqual(t, []any{len(done.Options), done.Options[0]["count"], done.Options[0]["label"]}, []any{2, float64(1), "G-6 | Same Goal"})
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
		compareEqual(t, []any{tc.query, done.Total, len(done.Rows), len(done.Options)}, []any{tc.query, tc.total, tc.total, tc.options})
		for _, row := range done.Rows {
			compareEqual(t, row["project"], source)
		}
	}
}

func checkProjectDataFailures(t *testing.T, home, a, b string, sa *store.Store) {
	missing := filepath.Join(t.TempDir(), "missing")
	compareEqual(t, os.Mkdir(missing, 0700), nil)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: missing}})
	var d consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	compareEqual(t, []any{d.Partial, len(d.Projects), d.Projects[2].Error != "", len(d.Tasks), d.Counts["done"]}, []any{true, 3, true, 4, 4})
	var list consoleProjectData
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	compareEqual(t, []any{list.Partial, len(list.Projects), list.Projects[2].Error != ""}, []any{true, 3, true})
	checkProjectPartialDone(t, a, sa)
	checkProjectProjectionFailure(t, a, b, sa)
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json"), "invalid")
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/projects"), &list)
	compareEqual(t, []any{list.Partial, list.RegistryError != "", len(list.Projects)}, []any{true, true, 1})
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
	compareEqual(t, []any{done.Partial, done.Total, len(done.Rows)}, []any{true, 4, 4})
	source, all := done.Rows[0]["project"].(string), []consoleRow{}
	for i := 0; i < 115; i++ {
		seq := min(i, 60) + 1
		all = append(all, consoleRow{"project": source, "project_name": "Source", "goal": fmt.Sprintf("g%02d", seq-1), "goal_title": "Title", "goal_seq": seq, "seq": i + 1, "title": "Task", "attempt": 1, "updated_at": "2026-01-01T00:00:00Z"})
	}
	for _, tc := range []struct {
		view               string
		page, total, count int
		selected           []string
	}{
		{"tasks", 2, 55, 5, []string{source + "/g60"}},
		{"goals", 1, 2, 2, []string{source + "/g60", source + "/g59"}},
		{"goals", 2, 61, 11, nil},
	} {
		page := consoleProjectDonePage(consoleProjectData{Done: all}, url.Values{"view": {tc.view}, "page": {fmt.Sprint(tc.page)}, "sort": {"goal"}, "goal": tc.selected})
		items := page["rows"].([]consoleRow)
		if tc.view == "goals" {
			items = page["groups"].([]consoleRow)
		}
		options := page["goal_options"].([]consoleRow)
		compareEqual(t, []any{page["total"], len(items), len(options), options[60]["count"]}, []any{tc.total, tc.count, 61, 55})
		if tc.view == "goals" && len(tc.selected) > 0 {
			compareEqual(t, []any{items[0]["goal"], items[1]["count"], len(items[1]["rows"].([]consoleRow))}, []any{"g59", 55, 55})
		}
	}
}

func checkProjectProjectionFailure(t *testing.T, a, b string, sa *store.Store) {
	var d consoleProjectData

	db, err := sql.Open("sqlite", filepath.Join(b, ".theora", "data", "core.sqlite3"))
	compareEqual(t, err, nil)
	_, err = db.Exec("UPDATE tasks SET touches='invalid' WHERE goal_id='g' AND id='t'")
	compareEqual(t, err, nil)
	compareEqual(t, db.Close(), nil)
	decodeProjectJSON(t, consoleGet(t, sa, a, "/api/project-board"), &d)
	compareEqual(t, []any{d.Partial, d.Projects[1].Error != "", len(d.Tasks), d.Counts["done"]}, []any{true, true, 2, 2})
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
		compareEqual(t, []any{path, out.Code}, []any{path, 400})
	}
}

func decodeProjectJSON(t *testing.T, text string, target any) {
	compareEqual(t, json.Unmarshal([]byte(text), target), nil)
}

func finishProjectTask(t *testing.T, s *store.Store, goal, id string, at time.Time) {
	ref := graph.TaskRef{GoalID: goal, ID: id}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "commit"}} {
		task, err := s.Task(context.Background(), ref)
		compareEqual(t, err, nil)
		tr, err := graph.Next(task, event)
		compareEqual(t, err, nil)
		compareEqual(t, s.ApplyTransition(context.Background(), ref, tr, at), nil)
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
		compareEqual(t, s.AddGoal(ctx, graph.Goal{ID: goal, Title: "Same Goal"}, tasks, edges), nil)
		if goal != "old" {
			id := "t"
			if goal == "g" {
				id = "done"
			}
			finishProjectTask(t, s, goal, id, time.Date(2026, 1, variant, 10, 0, 0, 0, time.UTC))
		}
	}
	_, err := s.CloseGoal(ctx, "old", "closed source", "human")
	compareEqual(t, err, nil)
	_, err = s.CloseGoal(ctx, "closed", "remaining work", "human")
	compareEqual(t, err, nil)
}
