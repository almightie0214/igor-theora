package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"reflect"
	"testing"
)

func caseConsoleSnapshotGraphTasks(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedConsoleGraphDone(t, s)
	addConsoleGraphGoal(t, s, `{"title":"A","spec":"A","tasks":[{"title":"A1","spec":"A1","touches":["a1.txt"]},{"title":"A2","spec":"A2","touches":["a2.txt"],"deps":["1"]},{"title":"A3","spec":"A3","touches":["a3.txt"],"deps":["G-1/T-1"]}]}`)
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "G-2", ID: "T-4"})
	addConsoleGraphGoal(t, s, `{"title":"C","spec":"C","tasks":[{"title":"C1","spec":"C1","touches":["c1.txt"]}]}`)
	if _, err := s.CloseGoal(context.Background(), "G-3", "operator", "human"); err != nil {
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
	if !reflect.DeepEqual(keys, []string{"G-2/T-5", "G-2/T-6", "G-2/T-7"}) {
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
	if !reflect.DeepEqual(keys, []string{"G-1/T-1", "G-2/T-4"}) || !reflect.DeepEqual(depths, map[string]int{"G-2/T-4": 0, "G-2/T-5": 1, "G-1/T-1": 0, "G-2/T-6": 1, "G-2/T-7": 2}) {
		t.Fatal(keys, depths)
	}
	if !reflect.DeepEqual(data.Tasks[2].Before, []string{"T-4", "T-5", "T-6"}) || !reflect.DeepEqual(data.Tasks[2].Deps, []string{"T-5", "T-6"}) {
		t.Fatal(data.Tasks[2])
	}
}

func addConsoleGraphGoal(t *testing.T, s *store.Store, spec string) {
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func seedConsoleGraphDone(t *testing.T, s *store.Store) {
	addConsoleGraphGoal(t, s, `{"title":"B","spec":"B","tasks":[{"title":"B1","spec":"B1","touches":["b1.txt"]},{"title":"B2","spec":"B2","touches":["b2.txt"]}]}`)
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		ref := graph.TaskRef{GoalID: "G-1", ID: id}
		if id == "T-3" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		}
		finishWaitsTask(t, s, ref)
	}
}
