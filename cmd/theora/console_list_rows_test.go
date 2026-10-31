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

func listTaskMetadata(t *testing.T, s *store.Store) map[string]map[string]any {
	_, rows, _, err := consoleTasks(t.Context(), s)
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
	paths := []string{"/api/snapshot", "/api/project-board", "/api/project-board?q=body-only-needle", "/api/project-done?q=body-only-needle", "/api/project-done?view=tasks&q=body-only-needle", "/api/done?q=body-only-needle"}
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
