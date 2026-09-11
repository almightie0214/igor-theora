package studio

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestM10T07ContextParkBudgetRecovery(t *testing.T) {
	for _, reason := range []string{"time_limit", "step_limit", string(ContextCapacityExceeded)} {
		t.Run(reason, func(t *testing.T) {
			ctx := context.Background()
			failed := errors.New("settlement response lost")
			s, c, executor, interrupted, calls, err := runContextGrowthFixture(t, failed)
			if !errors.Is(err, failed) || interrupted.Outcome != "interrupted" || calls != 1 {
				t.Fatalf("fixture: %+v %v", interrupted, err)
			}
			v, err := s.ContextHead(ctx, c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			setM10ParkBudget(t, s, c.Run, reason)
			if _, err = NewAgentExecutor(s, ReservationPort{}).CompleteContextPark(ctx, c.Lane, c.Run, v.ID); err == nil {
				t.Fatal("unsettled reservation cleared")
			}
			s = reopenM10ParkStore(t, s)
			executor.store = s
			setTestSettlement(executor, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
			if err = executor.SettleContextPark(ctx, c.Lane, c.Run, v.ID); err != nil {
				t.Fatal(err)
			}
			assertM10ActivePark(t, s, c, v, reason)
		})
	}
}

func setM10ParkBudget(t *testing.T, s *Store, run AgentRunID, reason string) {
	t.Helper()
	var err error
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	switch reason {
	case "time_limit":
		b.Limits.WallMilliseconds = &BudgetLimit{Value: 1000}
		b.WallMilliseconds = 1112
	case "step_limit":
		b.Limits.MaxSteps = &BudgetLimit{Value: b.Steps}
	}
	raw, err = json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_budget_accounts SET summary=? WHERE head=?`, raw, run); err != nil {
		t.Fatal(err)
	}
}

func assertM10ActivePark(t *testing.T, s *Store, c CodexDispatchCommand, v ContextView, reason string) {
	t.Helper()
	ctx := context.Background()

	a := NewAgentExecutor(s, ReservationPort{})
	command, active, terminal, err := s.nativeParkState(ctx, c.Lane, c.Run)
	if err != nil || terminal {
		t.Fatalf("active state: %v", err)
	}
	if err = a.parkNativeContext(ctx, command, *v.Invocation, &codexContextPark{view: v.ID}, &active); err != nil {
		t.Fatal(err)
	}
	wantOutcome := "budget_exhausted"
	if reason == string(ContextCapacityExceeded) {
		wantOutcome = reason
	}
	if active.Outcome != wantOutcome || active.Progress.Signal != reason {
		t.Fatalf("active park outcome=%s signal=%s", active.Outcome, active.Progress.Signal)
	}
	// Simulate a crash between durable progress and terminal persistence.
	s = reopenM10ParkStore(t, s)
	a = NewAgentExecutor(s, ReservationPort{})
	completed, err := a.CompleteContextPark(ctx, c.Lane, c.Run, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertM10ParkTerminal(t, a, c, v, completed, active, wantOutcome, reason)
}
func assertM10ParkTerminal(t *testing.T, a *AgentExecutor, c CodexDispatchCommand, v ContextView, completed, active LoopResult, wantOutcome, reason string) {
	t.Helper()
	ctx := context.Background()

	if completed.Outcome != wantOutcome || completed.Budget.Reason != reason || !completed.Budget.Resumable || completed.Progress != active.Progress || completed.Budget.Checkpoint.Signal != reason || completed.Budget.CheckpointRun != c.Run {
		t.Fatalf("recovered park: %+v", completed)
	}
	if completed.Budget.Steps != 1 || len(completed.Budget.InvocationMeters) != 1 || len(completed.Dispatches) != 1 || len(completed.Calls) != 1 {
		t.Fatalf("history lost: %+v", completed)
	}
	replay, err := a.CompleteContextPark(ctx, c.Lane, c.Run, v.ID)
	if err != nil || !reflect.DeepEqual(completed, replay) {
		t.Fatalf("terminal replay: %+v %v", replay, err)
	}
}

func reopenM10ParkStore(t *testing.T, s *Store) *Store {
	t.Helper()
	var seq int
	var name, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	s.db.Close()
	_, s = openJournal(t, path)
	return s
}
