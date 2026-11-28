package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkPauseStateWriter(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	executionCommand(t, s, 0, "task", "start", "G-1/T-1")
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	waiting := moveTask(t, s, ref, graph.Event{Kind: graph.AnswerWaitExpired})
	if waiting.PauseReason != graph.AnswerWait {
		t.Fatal(waiting)
	}
	tr, err := graph.Next(waiting, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*graph.Transition){
		func(tr *graph.Transition) { tr.FromPauseReason = graph.UserStop },
		func(tr *graph.Transition) { tr.PauseReason = graph.AnswerWait },
	} {
		invalid := tr
		change(&invalid)
		if err := s.ApplyTransition(context.Background(), ref, invalid, time.Time{}); !errors.Is(err, graph.ErrTransitionNotAllowed) {
			t.Fatal("invalid reason transition accepted", invalid, err)
		}
		after, err := s.Task(context.Background(), ref)
		if err != nil || !reflect.DeepEqual(after, waiting) {
			t.Fatal("rejected transition changed task", after, err)
		}
	}
	after := moveTask(t, s, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	var stored string
	if err := s.db.QueryRow("SELECT pause_reason FROM tasks WHERE goal_id='G-1' AND id='T-1'").Scan(&stored); err != nil || stored != "" || after.PauseReason != "" || after.Status != graph.Running || after.Attempt != waiting.Attempt {
		t.Fatal("answer did not clear reason atomically", stored, after, err)
	}
}
