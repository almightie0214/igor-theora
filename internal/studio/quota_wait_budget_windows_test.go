package studio

import (
	"context"
	"errors"
	"testing"
)

func TestCapacityWaitRetainsElapsedTelemetryWithoutTerminal(t *testing.T) {
	s, initial, port := configuredProductionRoute(t, false, func(c *AdmissionCommand, _ *admittedRoute) {})
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Used: 2, Capacity: 2}, nil
	}
	command := LoopCommand{Lane: initial.Lane, Run: initial.Run, Progress: ProgressPolicy{Revision: "wait-budget", WindowSteps: 10}}
	executor := NewAgentExecutor(s, port)
	http := newTestCodexExecutor(s, fixtureDispatchPort{})
	first, err := executor.ExecuteCodex(context.Background(), command, http)
	if !errors.Is(err, ErrRunWaiting) || first.Outcome != "waiting" {
		t.Fatal(first.Outcome, err)
	}
	if err := s.recordRunElapsed(context.Background(), command.Run, 86400000); err != nil {
		t.Fatal(err)
	}
	result, err := executor.ExecuteCodex(context.Background(), command, http)
	if !errors.Is(err, ErrRunWaiting) || result.Outcome != "waiting" {
		t.Fatal(result.Outcome, err)
	}
	var terminal []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, command.Run).Scan(&terminal); err != nil {
		t.Fatal(err)
	}
	if len(terminal) != 0 {
		t.Fatal("elapsed time sealed a waiting run")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.WaitForCapacity(ctx, command.Run, s.AvailabilityChanges()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
