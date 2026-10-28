package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkTaskInputRestart(t *testing.T) {
	for _, round := range []int{1, 2} {
		t.Run(string(rune('0'+round)), func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			taskInputSQL(t, f, "UPDATE run_control SET task_inputs_active=1")
			_, a := seedTaskImplementRun(t, f, "t1")
			if round == 2 {
				a = taskInputFixRound(t, f, a)
			}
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
			before := f.provider.count("t1/implementer")
			if _, err := agent.Run(ctx, spec); !errors.Is(err, context.Canceled) {
				t.Fatalf("saved request interruption: %v", err)
			}
			if f.provider.count("t1/implementer") != before {
				t.Fatal("saved request was sent before interruption")
			}
			a = restartTaskInputRun(t, f, a)
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
			a = restartTaskInputRun(t, f, a)
			calls := 0
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				calls++
				assertTaskInputBodies(t, req, "keep across empty runs")
				return writeSubmit("t1.txt", "continued\n"), nil
			})
			entry, err := f.e.roundEntry(f.ctx, a)
			if err != nil || entry != "capture" || calls != 1 {
				t.Fatalf("continued request: next=%s calls=%d err=%v", entry, calls, err)
			}
		})
	}
}

func restartTaskInputRun(t *testing.T, f *fixture, a *attemptState) *attemptState {
	if err := f.e.interruptOpenRuns(f.ctx, a.task); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	next, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || next == nil {
		t.Fatalf("restart: attempt=%v err=%v", next, err)
	}
	return next
}

func taskInputFixRound(t *testing.T, f *fixture, a *attemptState) *attemptState {
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
		t.Fatal(err)
	}
	a.result = map[string]string{"output": "fix gate"}
	if err := f.e.closeStage(f.ctx, a, &agent.RunError{Failure: string(graph.GateFailed)}, ""); err != nil {
		t.Fatal(err)
	}
	a.round = 2
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	a = restartTaskInputRun(t, f, a)
	if a.entry != "gate" || a.round != 1 || a.continuedFrom != 0 || strings.Contains(a.feedback, restartMessage) {
		t.Fatalf("unstarted fix round treated as continuation: entry=%s round=%d from=%d feedback=%q", a.entry, a.round, a.continuedFrom, a.feedback)
	}
	a.round, a.entry = 2, "implement"
	a.feedback = agent.BuildRoundMessage(a.round, a.gateOutput, nil)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	return a
}
