package studio

import (
	"context"
	"errors"
	"testing"
)

func TestCapacityWaitKeepsSingleExecutorAndRechecksStop(t *testing.T) {
	for _, stop := range []bool{false, true} {
		name := "continue"
		if stop {
			name = "stopped"
		}
		t.Run(name, func(t *testing.T) { testCapacityExecutionIdentity(t, stop) })
	}
}

func testCapacityExecutionIdentity(t *testing.T, stop bool) {
	t.Helper()
	f := newCheckpointRecoveryFixture(t)
	if _, err := f.store.db.Exec(`CREATE TRIGGER hold_checkpoint BEFORE INSERT ON studio_progress WHEN NEW.step=4 BEGIN SELECT RAISE(ABORT,'capacity fixture'); END`); err != nil {
		t.Fatal(err)
	}
	stopped, waits := false, 0
	guard := f.port.Guard
	f.port.Guard = func(ctx context.Context, claim CallExecutionClaim, apply func() error) error {
		if stopped {
			return ErrConflict
		}
		return guard(ctx, claim, apply)
	}
	f.command.OnWaiting = func(ctx context.Context, r LoopResult) error {
		waits++
		if waits != 1 {
			t.Fatal("capacity wait repeated without progress")
		}
		duplicate := f.command
		duplicate.OnWaiting = nil
		if _, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(ctx, duplicate, f.executor); !errors.Is(err, ErrConflict) {
			t.Fatal("second executor took over capacity wait", err)
		}
		if _, err := f.store.db.Exec(`DROP TRIGGER hold_checkpoint`); err != nil {
			return err
		}
		stopped = stop
		f.store.signalAvailability()
		return nil
	}
	r, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if waits != 1 {
		t.Fatal("capacity boundary not reached", waits, err)
	}
	if stop {
		if !errors.Is(err, ErrConflict) || f.sends != 4 {
			t.Fatal("post-wait Stop was bypassed", f.sends, err)
		}
		return
	}
	if err != nil || r.Outcome != "completed" || f.sends != 5 || r.Run != f.command.Run {
		t.Fatal("original executor could not continue", r.Outcome, f.sends, err)
	}
}
