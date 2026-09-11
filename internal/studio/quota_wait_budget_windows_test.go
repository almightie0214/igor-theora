package studio

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestWaitingWallBudgetSealsOnceWithoutRefill(t *testing.T) {
	s, initial, port := configuredProductionRoute(t, false, func(c *AdmissionCommand, _ *admittedRoute) { c.Budget.WallMilliseconds.Value = 400 })
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{false, 2, 2}, nil
	}
	command := LoopCommand{Lane: initial.Lane, Run: initial.Run, Progress: ProgressPolicy{Revision: "wait-budget", WindowSteps: 10}}
	executor := NewAgentExecutor(s, port)
	http := newTestCodexExecutor(s, fixtureDispatchPort{})
	first, err := executor.ExecuteCodex(context.Background(), command, http)
	if !errors.Is(err, ErrRunWaiting) || first.Outcome != "waiting" {
		t.Fatal(first.Outcome, err)
	}
	time.Sleep(450 * time.Millisecond)
	result, err := executor.ExecuteCodex(context.Background(), command, http)
	if err != nil || result.Outcome != "budget_exhausted" || result.Budget.Steps != 0 {
		t.Fatal(result.Outcome, err)
	}
	var before, after []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&before); err != nil {
		t.Fatal(err)
	}
	replay, err := executor.ExecuteCodex(context.Background(), command, http)
	if err != nil || !reflect.DeepEqual(result, replay) {
		t.Fatal("terminal replay", err)
	}
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("terminal replay changed budget")
	}
}
