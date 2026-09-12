package studio

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestM10T13ParkWallReaccountingPreservesReplay(t *testing.T) {
	for _, failTerminal := range []bool{false, true} {
		signal := string(ContextCapacityExceeded)
		t.Run(signal, func(t *testing.T) {
			ctx := context.Background()
			lost := errors.New("settlement response lost")
			s, c, executor, _, _, err := runContextGrowthFixture(t, lost)
			if !errors.Is(err, lost) {
				t.Fatal(err)
			}
			view, err := s.ContextHead(ctx, c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			setM10ParkBudget(t, s, c.Run, signal)
			setTestSettlement(executor, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
			if err = executor.SettleContextPark(ctx, c.Lane, c.Run, view.ID); err != nil {
				t.Fatal(err)
			}
			a := NewAgentExecutor(s, ReservationPort{})
			command, active, terminal, err := s.nativeParkState(ctx, c.Lane, c.Run)
			if err != nil || terminal {
				t.Fatal("expected active park", err)
			}
			if err = a.parkNativeContext(ctx, command, *view.Invocation, &codexContextPark{view: view.ID}, &active); err != nil {
				t.Fatal(err)
			}
			original := active.Progress
			s = finishM10T13ParkAfterWall(t, s, command, &active, failTerminal)
			replay, err := NewAgentExecutor(s, ReservationPort{}).CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
			if err != nil || !reflect.DeepEqual(active, replay) {
				t.Fatalf("wall reaccounting broke park replay: outcome=%s budget=%s signal=%s err=%v", active.Outcome, active.Budget.Reason, active.Progress.Signal, err)
			}
			stored, err := s.ProgressCheckpoint(ctx, c.Lane, c.Run, original.Step)
			if err != nil || stored != original || replay.Progress.Step != original.Step+1 || replay.Progress.Signal != "time_limit" {
				t.Fatal("park correction did not preserve append-only history", err)
			}
		})
	}
}

// Exercise the executor's final wall-accounting/persistence boundary, optionally
// losing terminal persistence after the corrected checkpoint becomes durable.
func finishM10T13ParkAfterWall(t *testing.T, s *Store, command LoopCommand, active *LoopResult, failTerminal bool) *Store {
	t.Helper()
	ctx := context.Background()
	manifest, err := s.Manifest(ctx, command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordCodexElapsed(ctx, command.Run, manifest.Admission.Budget.WallMilliseconds.Value+1); err != nil {
		t.Fatal(err)
	}
	if failTerminal {
		if _, err = s.db.Exec(`CREATE TRIGGER fail_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(FAIL,'terminal unavailable'); END`); err != nil {
			t.Fatal(err)
		}
	}
	err = NewAgentExecutor(s, ReservationPort{}).finishNativeLoop(ctx, command, active)
	if (err != nil) != failTerminal {
		t.Fatal("unexpected terminal persistence result", err)
	}
	s = reopenM10ParkStore(t, s)
	if failTerminal {
		if _, err = s.db.Exec(`DROP TRIGGER fail_terminal`); err != nil {
			t.Fatal(err)
		}
	}
	return s
}
