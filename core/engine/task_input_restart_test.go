package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"testing/synctest"
)

// Task inputs saved before an interruption are delivered on the attempt's next implement request.
func checkTaskInputRestart(t *testing.T) { synctest.Test(t, bubblecheckTaskInputRestart) }

func bubblecheckTaskInputRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "T-1")
	tellTaskInput(t, f, "keep across empty runs")
	ctx, cancel := context.WithCancel(f.waitCtx)
	defer cancel()
	spec := taskInputSpec(f, a)
	record := spec.TaskRequest
	spec.TaskRequest = func(ctx context.Context, data json.RawMessage, ids []int64) error {
		if err := record(ctx, data, ids); err != nil {
			return err
		}
		cancel()
		return nil
	}
	before := f.provider.count("T-1/implementer")
	if _, err := agent.Run(ctx, spec); !errors.Is(err, context.Canceled) {
		t.Fatalf("saved request interruption: %v", err)
	}
	if f.provider.count("T-1/implementer") != before {
		t.Fatal("saved request was sent before interruption")
	}
	a = restartTaskInputRun(t, f, a)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	a = restartTaskInputRun(t, f, a)
	calls := 0
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		calls++
		assertTaskInputBodies(t, req, "keep across empty runs")
		return writeSubmit("t1.txt", "continued\n"), nil
	})
	entry, err := f.e.roundEntry(f.ctx, a)
	if err != nil || entry != "capture" || calls != 1 {
		t.Fatalf("continued request: next=%s calls=%d err=%v", entry, calls, err)
	}
}

func restartTaskInputRun(t *testing.T, f *fixture, a *attemptState) *attemptState {
	if err := f.e.interruptOpenRuns(f.ctx, a.task); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	next, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || next == nil {
		t.Fatalf("restart: attempt=%v err=%v", next, err)
	}
	return next
}
