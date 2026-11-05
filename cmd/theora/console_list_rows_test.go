package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func seedListProject(t *testing.T) (string, *store.Store) {
	testHome(t)
	project, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"source","title":"Goal","spec":"goal full text","tasks":[{"id":"one","title":"First","spec":"body-only-needle","touches":["core/","docs/"]},{"id":"two","title":"Second","spec":"second body","touches":["cmd/"],"deps":["one"]}]}`))
	designOK(t, err)
	goal.Design = "goal design text"
	designOK(t, s.AddGoal(t.Context(), goal, tasks, edges))
	compareRun(t, s, "one", "implement", 1, 1, strings.Repeat("a", 40), "succeeded")
	compareRun(t, s, "one", "merge", 1, 1, strings.Repeat("b", 40), "succeeded")
	finishProjectTask(t, s, "source", "one", compareAt(1))
	ref := graph.TaskRef{GoalID: "source", ID: "two"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	_, err = s.StartRun(t.Context(), store.Run{GoalID: "source", TaskID: "two", Attempt: 1, Round: 2, Stage: "review", StartedAt: compareAt(2)})
	designOK(t, err)
	return project, s
}

func checkConsoleGoalScopedRead(t *testing.T) {
	project, s := seedListProject(t)
	seedTask(t, s)
	seedStatusFixGoal(t, s, "open")
	db := compareDB(t, project)
	compareSQL(t, db, "INSERT INTO task_edges VALUES('source','g','t','two')")
	compareSQL(t, db, "INSERT INTO task_edges VALUES('fix-7-1','source','two','fix')")
	paths := []string{"/api/goal/source", "/api/goal-tasks/source"}
	for _, done := range []bool{false, true} {
		if done {
			finishProjectTask(t, s, "g", "t", compareAt(3))
		}
		before := map[string]string{}
		for _, path := range paths {
			before[path] = consoleGet(t, s, project, path)
			checkScopedGoalResponse(t, before[path], path, done)
		}
		checkScopedGoalMatchesSnapshot(t, s, project, before[paths[0]])
		compareSQL(t, db, "UPDATE tasks SET touches='invalid-json' WHERE goal_id='fix-7-1'")
		if _, _, _, err := consoleTasks(t.Context(), s, ""); err == nil || !strings.Contains(err.Error(), "decode touches") {
			t.Fatal("unrelated Task must break the full read", err)
		}
		for _, path := range paths {
			compareEqual(t, consoleGet(t, s, project, path), before[path])
		}
		goals, rows, _, err := consoleTasks(t.Context(), s, "source")
		designOK(t, err)
		compareEqual(t, []any{len(goals), len(rows)}, []any{1, 3})
		compareSQL(t, db, "UPDATE tasks SET touches='[]' WHERE goal_id='fix-7-1'")
	}
	// Even an unreadable Goal definition cannot block the body-free expansion.
	before := consoleGet(t, s, project, paths[1])
	compareSQL(t, db, "UPDATE goals SET related_goals='invalid-json' WHERE id='source'")
	if _, err := s.Goal(t.Context(), "source"); err == nil {
		t.Fatal("fixture must reject a full Goal read")
	}
	compareEqual(t, consoleGet(t, s, project, paths[1]), before)
}

func checkScopedGoalMatchesSnapshot(t *testing.T, s *store.Store, project, raw string) {
	view, err := consoleExecutionSnapshot(t.Context(), s, consoleProjectSources(project).Sources[0].ID)
	designOK(t, err)
	want := []consoleRow{}
	for _, row := range view["tasks"].([]consoleRow) {
		if row["goal"] == "source" {
			row["execution_control"] = view["execution"]
			want = append(want, row)
		}
	}
	var detail map[string]any
	decodeProjectJSON(t, raw, &detail)
	compareEqual(t, string(mustJSON(t, detail["tasks"])), string(mustJSON(t, want)))
}

func checkScopedGoalResponse(t *testing.T, raw, path string, done bool) {
	var value map[string]any
	decodeProjectJSON(t, raw, &value)
	compareEqual(t, []any{value["id"], value["status"]}, []any{"source", "open"})
	if strings.Contains(path, "goal-tasks") {
		compareEqual(t, len(value), 5) // id, status, execution, tasks, source project
		for _, key := range []string{"spec", "design", "summary", "title"} {
			if _, exists := value[key]; exists {
				t.Fatal("Goal definition in expansion", key)
			}
		}
	} else {
		compareEqual(t, []any{value["spec"], value["design"]}, []any{"goal full text", "goal design text"})
	}
	rows := value["tasks"].([]any)
	compareEqual(t, len(rows), 3)
	for _, item := range rows {
		row := item.(map[string]any)
		compareEqual(t, row["goal"], "source")
		compareEqual(t, row["execution_control"], value["execution"])
		if row["execution"] == nil {
			t.Fatal("missing Task execution", row)
		}
		if row["id"] == "goal-review" {
			compareEqual(t, row["before"], []any{"one", "two"})
			compareEqual(t, row["links"], []any{"two"})
			compareEqual(t, row["deps"], []any{"two"})
		}
		if row["id"] == "two" {
			deps := []any{"g/t"}
			if done {
				deps = []any{}
			}
			compareEqual(t, row["deps"], deps)
			compareEqual(t, row["before"], []any{"g/t", "one"})
			compareEqual(t, row["after"], []any{"fix-7-1/fix", "goal-review"})
			compareEqual(t, []any{row["status"], row["stage"], row["round"]}, []any{"running", "review", float64(2)})
		}
	}
}

func listTaskMetadata(t *testing.T, s *store.Store) map[string]map[string]any {
	_, rows, _, err := consoleTasks(t.Context(), s, "")
	designOK(t, err)
	raw, err := json.Marshal(rows)
	designOK(t, err)
	var decoded []map[string]any
	designOK(t, json.Unmarshal(raw, &decoded))
	byID := map[string]map[string]any{}
	for _, row := range decoded {
		byID[row["id"].(string)] = row
	}
	return byID
}

func checkListTasks(t *testing.T, value any, want map[string]map[string]any, source string) int {
	count := 0
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			count += checkListTasks(t, item, want, source)
		}
	case map[string]any:
		if value["goal"] == "source" && value["id"] != nil && value["status"] != nil {
			for _, field := range []string{"spec", "touches"} {
				if _, ok := value[field]; ok {
					t.Fatalf("Task %v sent %s", value["id"], field)
				}
			}
			if source != "" {
				compareEqual(t, value["project"], source)
			}
			for key, expected := range want[value["id"].(string)] {
				if key != "spec" && key != "touches" {
					compareEqual(t, []any{value["id"], key, value[key]}, []any{value["id"], key, expected})
				}
			}
			count++
		}
		for _, item := range value {
			count += checkListTasks(t, item, want, source)
		}
	}
	return count
}

func checkConsoleListRead(t *testing.T) {
	project, s := seedListProject(t)
	want := listTaskMetadata(t, s)
	paths := []string{"/api/snapshot", "/api/project-search?q=body-only-needle", "/api/project-done?q=body-only-needle", "/api/project-done?view=tasks&q=body-only-needle", "/api/done?q=body-only-needle"}
	before := map[string]string{}
	for _, path := range paths {
		raw := consoleGet(t, s, project, path)
		var data map[string]any
		decodeProjectJSON(t, raw, &data)
		source := consoleProjectSources(project).Sources[0].ID
		if path == "/api/snapshot" || strings.HasPrefix(path, "/api/done") {
			source = ""
		}
		if checkListTasks(t, data, want, source) == 0 {
			t.Fatal("missing Task list", path)
		}
		before[path] = raw
	}
	checkListDetails(t, s, project, "body-only-needle")
	long := strings.Repeat("long body 世界\n", 10000) + "body-only-needle"
	db := compareDB(t, project)
	compareSQL(t, db, "UPDATE tasks SET spec=? WHERE goal_id='source' AND id='one'", long)
	for _, path := range paths {
		compareEqual(t, consoleGet(t, s, project, path), before[path])
	}
	checkListDetails(t, s, project, long)
	var done historyPage
	decodeProjectJSON(t, before["/api/project-done?q=body-only-needle"], &done)
	group := done.Groups[0]
	compareEqual(t, []any{group["goal_done"], group["goal_total"], group["completed_at"], group["activity_at"]}, []any{float64(1), float64(3), "", compareAt(1).Format(time.RFC3339)})
}

func checkListDetails(t *testing.T, s *store.Store, project, spec string) {
	var task, goal, candidates, search map[string]any
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/task/source/one"), &task)
	compareEqual(t, task["spec"], spec)
	compareEqual(t, task["touches"], []any{"core/", "docs/"})
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/goal/source"), &goal)
	compareEqual(t, []any{goal["spec"], goal["design"]}, []any{"goal full text", "goal design text"})
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/compare/candidates?q=body-only-needle"), &candidates)
	rows := candidates["rows"].([]any)
	compareEqual(t, len(rows), 1)
	compareEqual(t, rows[0].(map[string]any)["touches"], float64(2))
	decodeProjectJSON(t, consoleGet(t, s, project, "/api/project-search?q="+url.QueryEscape("body-only-needle")), &search)
	matches := search["matches"].([]any)
	compareEqual(t, len(matches), 1)
	compareEqual(t, matches[0].(map[string]any)["id"], "one")
}
