package release

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func additionStore(t *testing.T) (*store.Store, int64) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g", Spec: "g"}, []graph.Task{{GoalID: "g", ID: "t", Title: "t", Spec: "t", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: 1, Stage: "land", StartedAt: testClock{}.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return s, id
}

func additionCase(kind string) taskAddition {
	a := taskAddition{Task: graph.Task{GoalID: "g", ID: "fix-1", Title: "fix", Spec: "fix", Touches: []string{"x.go"}}, Result: Result{Goal: "g", Needs: "fix", AddedTask: "fix-1"}}
	switch kind {
	case "task_goal":
		a.Task.GoalID = "other"
	case "result_goal":
		a.Result.Goal = "other"
	case "empty_id":
		a.Task.ID = ""
	case "unlinked_id":
		a.Result.AddedTask = "fix-2"
	case "kind":
		a.Result.Needs = "other"
	case "closed_link":
		a.Task.ID, a.Result.AddedTask = "fix-2", "fix-2"
	}
	return a
}

func writeAdditionCase(t *testing.T, s *store.Store, id int64, kind string) (string, string) {
	ctx := context.Background()
	status, result := "running", ""
	if kind == "closed_link" || kind == "no_plan" {
		data, err := json.Marshal(additionCase("").Result)
		if err != nil {
			t.Fatal(err)
		}
		status, result = "succeeded", string(data)
		if err := s.FinishRun(ctx, id, status, "", result, store.Usage{}, testClock{}.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if kind != "no_plan" {
		data, err := json.Marshal(map[string]any{"land_addition": additionCase(kind)})
		if err != nil {
			t.Fatal(err)
		}
		if kind == "json" {
			// Valid JSON passes the usage trigger's note parsing, but the wrong
			// addition type still makes Runner.Reset fail during JSON decoding.
			data = []byte(`{"land_addition":"invalid"}`)
		}
		if err := s.AppendEvent(ctx, id, "note", string(data), testClock{}.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return status, result
}

func TestLandAdditionRejectsInvalidSource(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"task_goal", "result_goal", "empty_id", "unlinked_id", "kind", "closed_link", "no_plan", "json"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, id := additionStore(t)
			status, result := writeAdditionCase(t, s, id, kind)
			rn := Runner{Store: s, Clock: testClock{}}
			if err := rn.Reset(ctx); err == nil {
				t.Fatal("invalid addition accepted")
			}
			tasks, err := s.Tasks(ctx, "g")
			if err != nil || len(tasks) != 1 {
				t.Fatalf("invalid addition published: %+v %v", tasks, err)
			}
			runs, err := s.Runs(ctx, graph.TaskRef{GoalID: "g", ID: "t"}, nil)
			if err != nil || len(runs) != 1 || runs[0].Status != status || runs[0].Result != result {
				t.Fatalf("invalid source mutated: %+v %v", runs, err)
			}
		})
	}
}
