package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleLinksDropImplied(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addConsoleGraphGoal(t, s, `{"id":"b","title":"B","spec":"s","tasks":[{"id":"b1","title":"B1","spec":"s","touches":["b.txt"]}]}`)
	addConsoleGraphGoal(t, s, `{"id":"a","title":"A","spec":"s","tasks":[{"id":"a1","title":"A1","spec":"s","touches":["a1.txt"]},{"id":"a2","title":"A2","spec":"s","touches":["a2.txt"],"deps":["a1"]},{"id":"a3","title":"A3","spec":"s","touches":["a3.txt"],"deps":["a1","a2","b/b1"]}]}`)
	var data struct {
		Tasks []struct {
			Goal, ID            string
			Before, Links, Deps []string
		}
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range data.Tasks {
		if row.Goal == "a" && row.ID == "a3" {
			found = true
			if !reflect.DeepEqual(row.Links, []string{"a2", "b/b1"}) || !reflect.DeepEqual(row.Deps, row.Links) || !reflect.DeepEqual(row.Before, []string{"a1", "a2", "b/b1"}) {
				t.Fatal(row)
			}
		}
	}
	if !found {
		t.Fatal("a3 not in snapshot")
	}
	for _, rows := range [][]consoleRow{
		{{"goal": "a", "id": "a1", "before": []string{"a2"}, "status": graph.Pending}, {"goal": "a", "id": "a2", "before": []string{"a1"}, "status": graph.Pending}},
		{{"goal": "a", "id": "b", "before": []string{"c"}, "status": graph.Pending}, {"goal": "a", "id": "c", "before": []string{"b"}, "status": graph.Pending}, {"goal": "a", "id": "x", "before": []string{"b", "c"}, "status": graph.Pending}},
	} {
		consoleLinks(rows)
		for _, row := range rows {
			if !reflect.DeepEqual(row["links"], row["before"]) {
				t.Fatal(row)
			}
		}
	}
}

func TestConsoleTouchWaitsFromRunState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, state string
		child       bool
		want        []string
	}{
		{"running", `{"touch_waits":{"x/x1":["y/y1"]}}`, true, []string{"y/y1"}},
		{"stopped", `{"touch_waits":{"x/x1":["y/y1"]}}`, false, []string{}},
		{"restarting", fmt.Sprintf(`{"parent":{"pid":%d},"touch_waits":{"x/x1":["y/y1"]}}`, os.Getpid()), false, []string{}},
		{"missing key", `{}`, true, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, s := projectStore(t)
			addConsoleGraphGoal(t, s, `{"id":"y","title":"Y","spec":"s","tasks":[{"id":"y1","title":"Y1","spec":"s","touches":["a"]}]}`)
			addConsoleGraphGoal(t, s, `{"id":"x","title":"X","spec":"s","tasks":[{"id":"x1","title":"X1","spec":"s","touches":["a"]}]}`)
			writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), tc.state)
			if tc.child {
				writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
			}
			var data struct {
				Tasks []struct {
					Goal, ID string
					Waits    []string
				}
				Goals []struct {
					ID       string
					WaitsFor []consoleRow `json:"waits_for"`
				}
				Engine struct {
					State      string
					Restarting bool
				}
			}
			if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
				t.Fatal(err)
			}
			if len(data.Tasks) != 2 {
				t.Fatal("missing open tasks", data.Tasks)
			}
			for _, row := range data.Tasks {
				if row.Goal == "x" && !reflect.DeepEqual(row.Waits, tc.want) {
					t.Fatal(row, tc.want)
				}
			}
			wantGoals := []consoleRow{}
			if len(tc.want) > 0 {
				wantGoals = []consoleRow{{"goal": "y", "seq": float64(4), "kind": "touches"}}
			}
			found := false
			for _, g := range data.Goals {
				if g.ID != "x" {
					continue
				}
				found = true
				if !reflect.DeepEqual(g.WaitsFor, wantGoals) {
					t.Fatal(g, wantGoals)
				}
			}
			if !found {
				t.Fatal("missing waiting Goal")
			}
			wantState := "running"
			if tc.name == "stopped" {
				wantState = "stopped"
			}
			if data.Engine.State != wantState {
				t.Fatal(data.Engine)
			}
			if data.Engine.Restarting != (tc.name == "restarting") {
				t.Fatal(data.Engine)
			}
		})
	}
}

func TestConsoleGoalWaitsFor(t *testing.T) {
	t.Parallel()
	goals := []consoleRow{{"id": "x", "seq": 3, "status": "open"}, {"id": "y", "seq": 2, "status": "open"}, {"id": "z", "seq": 1, "status": "open"}, {"id": "w", "seq": 4, "status": "open"}}
	tasks := []consoleRow{{"goal": "x", "id": "x1", "status": graph.Pending, "deps": []string{}, "waits": []string{"y/y1", "x/x2", "y/y2"}}}
	consoleGoalWaitsFor(goals, tasks)
	if !reflect.DeepEqual(goals[0]["waits_for"], []consoleRow{{"goal": "y", "seq": 2, "kind": "touches"}}) {
		t.Fatal(goals)
	}
	tasks = append(tasks, consoleRow{"goal": "x", "id": "x2", "status": graph.Pending, "deps": []string{"y/y1", "z/z1"}, "waits": []string{}})
	tasks = append(tasks, consoleRow{"goal": "x", "id": "x3", "status": graph.Done, "deps": []string{"w/w1"}, "waits": []string{}})
	consoleGoalWaitsFor(goals, tasks)
	if !reflect.DeepEqual(goals[0]["waits_for"], []consoleRow{{"goal": "z", "seq": 1, "kind": "dep"}, {"goal": "y", "seq": 2, "kind": "dep"}}) {
		t.Fatal(goals)
	}
	for _, state := range []string{"done", "closed"} {
		goals[0]["status"] = state
		consoleGoalWaitsFor(goals, tasks)
		if !reflect.DeepEqual(goals[0]["waits_for"], []consoleRow{}) {
			t.Fatal(goals)
		}
	}
}
