package store

import (
	"errors"
	"testing"
	"time"
)

func TestGoalSpendUSD(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := t.Context()
	if got, err := s.GoalSpendUSD(ctx, ref.GoalID); err != nil || got != 0 {
		t.Fatalf("empty spend = %v, %v", got, err)
	}
	for _, call := range []JudgeCall{
		{GoalID: ref.GoalID, EstimatedUSD: new(0.25)},
		{GoalID: ref.GoalID, EstimatedUSD: new(0.5)},
		{GoalID: ref.GoalID},
		{GoalID: "G-other", EstimatedUSD: new(99.0)},
	} {
		call.At = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		call.TaskID = ref.ID
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.GoalSpendUSD(ctx, ref.GoalID); err != nil || got != 0.75 {
		t.Fatalf("cumulative spend = %v, %v", got, err)
	}
}

func TestGoalLimitStopAtomic(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(map[bool]string{false: "budget", true: "split"}[split], func(t *testing.T) {
			s := newStore(t)
			ref := addTasks(t, s)
			ctx := t.Context()
			at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			run, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "capture", StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			generation, err := s.SelectExecution(ctx, ExecutionRequest{Scope: "goal", Action: "start", Target: ref.GoalID})
			if err != nil {
				t.Fatal(err)
			}
			stop := func(generation int64) error {
				if split {
					return s.StopTaskForSplitLimit(ctx, ref, run, generation, "limit reached", at)
				}
				return s.StopGoalForBudget(ctx, ref, generation, "limit reached", at)
			}
			if err := stop(generation - 1); !errors.Is(err, ErrExecutionGeneration) {
				t.Fatalf("stale stop: %v", err)
			}
			table := "task_inputs"
			if split {
				table = "events"
			}
			inputCount(t, s.db, "SELECT COUNT(*) FROM "+table, 0)
			if _, err := s.db.Exec("CREATE TRIGGER reject_limit_notice BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT,'notice failed'); END"); err != nil {
				t.Fatal(err)
			}
			if err := stop(generation); err == nil {
				t.Fatal("notice failure ignored")
			}
			state, err := s.TaskExecution(ctx, ref)
			if err != nil || !state.Selected {
				t.Fatalf("failed notice deselected task: %+v %v", state, err)
			}
			control, err := s.ExecutionControl(ctx)
			if err != nil || control.Generation != generation {
				t.Fatalf("failed notice advanced generation: %+v %v", control, err)
			}
		})
	}
}
