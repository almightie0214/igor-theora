package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestMissingRecordsHaveDistinctErrors(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	missing := graph.TaskRef{GoalID: ref.GoalID, ID: "missing"}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	_, taskErr := s.Task(ctx, missing)
	transitionErr := s.ApplyTransition(ctx, missing, graph.Transition{}, at)
	_, runErr := s.LastRun(ctx, ref, "prepare")
	finishErr := s.FinishRun(ctx, 999, "succeeded", "", "{}", Usage{}, at)
	for _, test := range []struct {
		name string
		err  error
		want error
	}{
		{"task", taskErr, ErrTaskNotFound},
		{"transition", transitionErr, ErrTaskNotFound},
		{"last run", runErr, ErrRunNotFound},
		{"finish run", finishErr, ErrRunNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !errors.Is(test.err, test.want) {
				t.Fatalf("error = %v; want %v", test.err, test.want)
			}
			for _, other := range []error{sql.ErrNoRows, ErrTaskNotFound, ErrRunNotFound, ErrRunAlreadyFinished} {
				if other != test.want && errors.Is(test.err, other) {
					t.Fatalf("error %v also matches %v", test.err, other)
				}
			}
		})
	}
}

func TestCanceledRecordOperationsKeepCause(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	_, taskErr := s.Task(ctx, ref)
	transitionErr := s.ApplyTransition(ctx, ref, graph.Transition{}, at)
	_, runErr := s.LastRun(ctx, ref, "prepare")
	finishErr := s.FinishRun(ctx, 999, "succeeded", "", "{}", Usage{}, at)
	for name, err := range map[string]error{"task": taskErr, "transition": transitionErr, "last run": runErr, "finish run": finishErr} {
		t.Run(name, func(t *testing.T) {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v; want cancellation", err)
			}
			for _, missing := range []error{ErrTaskNotFound, ErrRunNotFound, ErrRunAlreadyFinished} {
				if errors.Is(err, missing) {
					t.Fatalf("cancellation also matches %v", missing)
				}
			}
		})
	}
}
