package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnStop(t *testing.T) {
	for _, row := range []struct {
		name     string
		record   error
		canceled bool
	}{
		{"stop with record error", errors.New("choice record failed"), false},
		{"stop with independent write interrupt", workerError(tickDBError(9)), true},
	} {
		t.Run(row.name, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			ctx := f.ctx
			if row.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			stopped := &agent.RunError{Failure: string(graph.Interrupted), Cause: store.ErrTaskInputStopped}
			combined := errors.Join(stopped, row.record)
			out := f.e.choiceOutcome(ctx, combined)
			if out.err != combined || !errors.Is(out.err, row.record) || out.event.Failure == graph.Interrupted {
				t.Fatal("stop hid actual record error", out)
			}
		}))
	}
}
