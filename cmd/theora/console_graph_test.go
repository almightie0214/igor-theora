package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleSnapshotGraphTasks(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedConsoleGraphDone(t, s)
	addConsoleGraphGoal(t, s, `{"id":"a","title":"A","spec":"A","tasks":[{"id":"a1","title":"A1","spec":"A1","touches":["a1.txt"]},{"id":"a2","title":"A2","spec":"A2","touches":["a2.txt"],"deps":["a1"]},{"id":"a3","title":"A3","spec":"A3","touches":["a3.txt"],"deps":["b/b1"]}]}`)
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "a1"})
	addConsoleGraphGoal(t, s, `{"id":"c","title":"C","spec":"C","tasks":[{"id":"c1","title":"C1","spec":"C1","touches":["c1.txt"]}]}`)
	if _, err := s.CloseGoal(context.Background(), "c", "operator", "human"); err != nil {
		t.Fatal(err)
	}
	type taskRow struct {
		Goal, ID, Status string
		Depth            int
		Before, Deps     []string
	}
	var data struct {
		Tasks      []taskRow      `json:"tasks"`
		GraphTasks []taskRow      `json:"graph_tasks"`
		Counts     map[string]int `json:"counts"`
		Inbox      []consoleRow   `json:"inbox"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(data.Counts, map[string]int{"pending": 3, "done": 4, "ready": 0, "running": 0, "blocked": 0}) || len(data.Inbox) != 0 {
		t.Fatal(data)
	}
	keys := []string{}
	depths := map[string]int{}
	for _, row := range data.Tasks {
		keys = append(keys, row.Goal+"/"+row.ID)
		depths[row.Goal+"/"+row.ID] = row.Depth
		if row.Status != "pending" {
			t.Fatal(row)
		}
	}
	if !reflect.DeepEqual(keys, []string{"a/a2", "a/a3", "a/goal-review"}) {
		t.Fatal(keys)
	}
	keys = []string{}
	for _, row := range data.GraphTasks {
		keys = append(keys, row.Goal+"/"+row.ID)
		depths[row.Goal+"/"+row.ID] = row.Depth
		if row.Status != "done" {
			t.Fatal(row)
		}
	}
	if !reflect.DeepEqual(keys, []string{"a/a1", "b/b1"}) || !reflect.DeepEqual(depths, map[string]int{"a/a1": 0, "a/a2": 1, "b/b1": 0, "a/a3": 1, "a/goal-review": 2}) {
		t.Fatal(keys, depths)
	}
	if !reflect.DeepEqual(data.Tasks[2].Before, []string{"a1", "a2", "a3"}) || !reflect.DeepEqual(data.Tasks[2].Deps, []string{"a2", "a3"}) {
		t.Fatal(data.Tasks[2])
	}
}

func seedConsoleGraphDone(t *testing.T, s *store.Store) {
	addConsoleGraphGoal(t, s, `{"id":"b","title":"B","spec":"B","tasks":[{"id":"b1","title":"B1","spec":"B1","touches":["b1.txt"]},{"id":"b2","title":"B2","spec":"B2","touches":["b2.txt"]}]}`)
	for _, id := range []string{"b1", "b2", "goal-review"} {
		ref := graph.TaskRef{GoalID: "b", ID: id}
		if id == "goal-review" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		}
		finishWaitsTask(t, s, ref)
	}
}

func addConsoleGraphGoal(t *testing.T, s *store.Store, spec string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleDepthsCycle(t *testing.T) {
	t.Parallel()
	rows := []consoleRow{
		{"goal": "a", "id": "a1", "before": []string{"a2"}},
		{"goal": "a", "id": "a2", "before": []string{"a1"}},
	}
	consoleDepths(rows[:1], rows[1:])
	for _, row := range rows {
		if depth, ok := row["depth"].(int); !ok || depth != 0 {
			t.Fatal(row)
		}
	}
}

func TestConsoleDepthsOverlappingCycles(t *testing.T) {
	t.Parallel()
	for _, links := range [][]string{{"b", "c", "root"}, {"c", "root", "b"}} {
		for i := 0; i < 100; i++ {
			rows := []consoleRow{
				{"goal": "g", "id": "a", "before": links},
				{"goal": "g", "id": "b", "before": []string{"a"}},
				{"goal": "g", "id": "c", "before": []string{"a"}},
				{"goal": "g", "id": "d", "before": []string{"c"}},
				{"goal": "g", "id": "e", "before": []string{"d"}},
				{"goal": "g", "id": "root", "before": []string{}},
			}
			consoleDepths(rows[:3], rows[3:])
			for j, want := range []int{0, 0, 0, 1, 2, 0} {
				if got, ok := rows[j]["depth"].(int); !ok || got != want {
					t.Fatalf("iteration %d, links %v: row %v, want depth %d", i, links, rows[j], want)
				}
			}
		}
	}
}

func TestConsoleDepthsJoinedCycles(t *testing.T) {
	t.Parallel()
	for i := 0; i < 100; i++ {
		rows := []consoleRow{
			{"goal": "g", "id": "a", "before": []string{"b", "d"}},
			{"goal": "g", "id": "b", "before": []string{"c"}},
			{"goal": "g", "id": "c", "before": []string{"a"}},
			{"goal": "g", "id": "d", "before": []string{"b"}},
			{"goal": "g", "id": "e", "before": []string{"d"}},
			{"goal": "other", "id": "a", "before": []string{"a"}},
		}
		consoleDepths(rows[:4], rows[4:])
		for j, want := range []int{0, 0, 0, 0, 1, 0} {
			if got, ok := rows[j]["depth"].(int); !ok || got != want {
				t.Fatalf("iteration %d: row %v, want depth %d", i, rows[j], want)
			}
		}
	}
}

func TestConsoleGraphSourcesDirectOnly(t *testing.T) {
	t.Parallel()
	all := []consoleRow{
		{"goal": "a", "id": "a1", "before": []string{"b/b1", "c/c1"}},
		{"goal": "a", "id": "a2", "before": []string{"a1", "b/b1", "d/d1"}},
		{"goal": "b", "id": "b1", "before": []string{"d/d2"}},
		{"goal": "c", "id": "c1", "before": []string{}},
		{"goal": "d", "id": "d1", "before": []string{}},
		{"goal": "d", "id": "d2", "before": []string{}},
	}
	tasks := []consoleRow{all[1], all[4]}
	rows := consoleGraphSources(tasks, all[:1], all)
	if !reflect.DeepEqual(rows, []consoleRow{all[0], all[2], all[3]}) {
		t.Fatal(rows)
	}
	consoleDepths(tasks, rows)
	if all[0]["depth"] != 1 || all[1]["depth"] != 2 || all[2]["depth"] != 0 || all[5]["depth"] != nil {
		t.Fatal(all)
	}
}

func TestConsoleSnapshotGraphTasksEmpty(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
		t.Fatal(err)
	}
	if string(data["graph_tasks"]) != "[]" {
		t.Fatal(string(data["graph_tasks"]))
	}
}
