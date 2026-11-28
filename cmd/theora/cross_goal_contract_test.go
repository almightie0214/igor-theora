package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"reflect"
	"testing"
	"time"
)

func caseSnapshotCrossGoalDeps(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedWaits(t, s)
	for _, done := range []bool{false, true} {
		if done {
			finishWaitsTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
		}
		assertWaitsSnapshot(t, consoleGet(t, s, dir, "/api/snapshot"), done)
		assertWaitsRelated(t, consoleGet(t, s, dir, "/api/task/G-2/T-4"), done)
		assertWaitsSource(t, consoleGet(t, s, dir, "/api/task/G-1/T-1"))
	}
}

func assertWaitsRelated(t *testing.T, text string, done bool) {
	var detail waitsRow
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Related) != 3 || detail.Related[0].Goal != "G-1" || detail.Related[0].ID != "T-1" || detail.Related[0].Seq == 0 || detail.Related[0].Title != "First" {
		t.Fatalf("related=%+v", detail.Related)
	}
	status := "ready"
	if done {
		status = "done"
	}
	if detail.Related[0].Status != status {
		t.Fatal(detail.Related)
	}
}

func assertWaitsSnapshot(t *testing.T, text string, done bool) {
	var snapshot struct{ Tasks []waitsRow }
	if err := json.Unmarshal([]byte(text), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, row := range snapshot.Tasks {
		if row.Goal != "G-2" || row.ID != "T-4" {
			continue
		}
		deps := []string{"G-1/T-1"}
		if done {
			deps = []string{}
		}
		if !reflect.DeepEqual(row.Deps, deps) || !reflect.DeepEqual(row.Before, []string{"G-1/T-1", "G-1/T-2"}) || !reflect.DeepEqual(row.After, []string{"T-8"}) {
			t.Fatalf("done=%v row=%+v", done, row)
		}
		return
	}
	t.Fatal("B task missing")
}

func assertWaitsSource(t *testing.T, text string) {
	var detail waitsRow
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Before) != 0 || len(detail.Deps) != 0 || !reflect.DeepEqual(detail.After, []string{"T-3", "G-2/T-4", "G-2/T-7"}) || len(detail.Related) != 3 || detail.Related[1].Goal != "G-2" {
		t.Fatalf("source=%+v", detail)
	}
}

func finishWaitsTask(t *testing.T, s *store.Store, ref graph.TaskRef) {
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "merged-" + ref.GoalID + "-" + ref.ID}} {
		task, err := s.Task(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(context.Background(), ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
}

func seedWaits(t *testing.T, s *store.Store) {
	for _, data := range []string{
		`{"title":"A","spec":"A","tasks":[{"title":"First","spec":"First","touches":["t1.txt"]},{"title":"Done","spec":"Done","touches":["d.txt"]}]}`,
		`{"title":"B","spec":"B","tasks":[{"title":"Second","spec":"Second","touches":["t1.txt"],"deps":["G-1/T-1","G-1/T-2"]},{"title":"Local","spec":"Local","touches":["local.txt"]},{"title":"Same","spec":"Same","touches":["t2.txt"],"deps":["2"]},{"title":"Mix","spec":"Mix","touches":["mix.txt"],"deps":["G-1/T-1","2","G-1/T-2"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.RegisterGoal(context.Background(), goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"})
}

type waitsRow struct {
	Goal, ID, Title, Status string
	Seq                     int
	Deps, Before, After     []string
	Related                 []waitsRow
}
