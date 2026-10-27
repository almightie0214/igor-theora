package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestDecisionRecord(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ref := addTasks(t, s)
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	parent, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: parent, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	d := Decision{RunID: parent, Goal: ref.GoalID, Task: ref.ID, Attempt: 1, Round: 2, CallID: "call", Situation: "situation", Choice: "choice", Reason: "reason", Paths: []string{"one"}}
	var pair [2]Decision
	var failures [2]error
	var wait sync.WaitGroup
	for i, db := range []*Store{s, other} {
		wait.Add(1)
		go func(i int, db *Store) {
			defer wait.Done()
			pair[i], failures[i] = db.RecordDecision(ctx, d, at)
		}(i, db)
	}
	wait.Wait()
	if failures[0] != nil || failures[1] != nil || pair[0].Seq == 0 || !reflect.DeepEqual(pair[0], pair[1]) {
		t.Fatalf("concurrent duplicate: %+v %+v", pair, failures)
	}
	changed := d
	changed.Reason = "another reason"
	if _, err := s.RecordDecision(ctx, changed, at); err == nil {
		t.Fatal("different content reused call id")
	}
	wrong := d
	wrong.Goal = "other"
	if _, err := s.RecordDecision(ctx, wrong, at); err == nil {
		t.Fatal("incorrect ownership accepted")
	}
	laneDecision := d
	laneDecision.RunID, laneDecision.Lane = lane, true
	laneDecision.Choice = "lane choice"
	laneDecision, err = s.RecordDecision(ctx, laneDecision, at)
	if err != nil || laneDecision.Seq <= pair[0].Seq {
		t.Fatalf("lane decision: %+v %v", laneDecision, err)
	}
	checkDecisionReads(t, s, ref, []Decision{pair[0], laneDecision})
}

func checkDecisionReads(t *testing.T, s *Store, ref graph.TaskRef, want []Decision) {
	ctx := context.Background()
	got, err := s.Decisions(ctx, ref)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("task decisions: %+v %v", got, err)
	}
	refs, err := s.DecisionTasks(ctx)
	if err != nil || !reflect.DeepEqual(refs, []graph.TaskRef{ref}) {
		t.Fatalf("decision tasks: %+v %v", refs, err)
	}
	if got, err := s.Decisions(ctx, graph.TaskRef{GoalID: ref.GoalID, ID: "b"}); err != nil || len(got) != 0 {
		t.Fatalf("other task: %+v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.RecordDecision(cancelled, want[0], time.Time{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled write: %v", err)
	}
	if _, err := s.Decisions(cancelled, ref); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: %v", err)
	}
}
