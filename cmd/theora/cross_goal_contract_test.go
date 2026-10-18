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
	t.Parallel()
	dir, s := projectStore(t)
	seedWaits(t, s)
	for _, done := range []bool{false, true} {
		if done {
			finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "t1"})
		}
		assertWaitsSnapshot(t, consoleGet(t, s, dir, "/api/snapshot"), done)
		assertWaitsRelated(t, consoleGet(t, s, dir, "/api/task/b/t1"), done)
		assertWaitsSource(t, consoleGet(t, s, dir, "/api/task/a/t1"))
	}
}

func assertWaitsRelated(t *testing.T, text string, done bool) {
	var detail waitsRow
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Related) != 3 || detail.Related[1].Goal != "a" || detail.Related[1].ID != "t1" || detail.Related[1].Seq == 0 || detail.Related[1].Title != "First" {
		t.Fatalf("related=%+v", detail.Related)
	}
	status := "ready"
	if done {
		status = "done"
	}
	if detail.Related[1].Status != status {
		t.Fatal(detail.Related)
	}
}

func assertWaitsSnapshot(t *testing.T, text string, done bool) {
	var snapshot struct{ Tasks []waitsRow }
	if err := json.Unmarshal([]byte(text), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, row := range snapshot.Tasks {
		if row.Goal != "b" || row.ID != "t1" {
			continue
		}
		deps := []string{"a/t1"}
		if done {
			deps = []string{}
		}
		if !reflect.DeepEqual(row.Deps, deps) || !reflect.DeepEqual(row.Before, []string{"a/d", "a/t1"}) || !reflect.DeepEqual(row.After, []string{"goal-review"}) {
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
	if len(detail.Before) != 0 || len(detail.Deps) != 0 || !reflect.DeepEqual(detail.After, []string{"goal-review", "b/mix", "b/t1"}) || len(detail.Related) != 3 || detail.Related[1].Goal != "b" {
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
		`{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"First","spec":"First","touches":["t1.txt"]},{"id":"d","title":"Done","spec":"Done","touches":["d.txt"]}]}`,
		`{"id":"b","title":"B","spec":"B","tasks":[{"id":"t1","title":"Second","spec":"Second","touches":["t1.txt"],"deps":["a/t1","a/d"]},{"id":"local","title":"Local","spec":"Local","touches":["local.txt"]},{"id":"t2","title":"Same","spec":"Same","touches":["t2.txt"],"deps":["local"]},{"id":"mix","title":"Mix","spec":"Mix","touches":["mix.txt"],"deps":["a/t1","local","a/d"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "d"})
}

type waitsRow struct {
	Goal, ID, Title, Status string
	Seq                     int
	Deps, Before, After     []string
	Related                 []waitsRow
}
