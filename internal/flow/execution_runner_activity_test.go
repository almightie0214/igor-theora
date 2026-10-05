package flow

import (
	"context"

	"sync/atomic"
	"testing"
)

func TestExecutionRunnerActivityExtendsThroughResultConsumption(t *testing.T) {
	var active atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner := &ExecutionRunner{ctx: ctx, dispatch: make(map[ExecutionDispatch]context.CancelFunc), results: make(chan executionRunnerResult, 1), wake: make(chan struct{}, 1)}
	runner.ports = ExecutionRunnerPorts{BeginActivity: func() (func(), bool) { active.Add(1); return func() { active.Add(-1) }, true }, Execute: func(context.Context, ExecutionRequest) (SettleCommand, error) { return SettleCommand{}, nil }}
	runner.execute(ExecutionRequest{Project: "project", RunID: "run"})
	result := <-runner.results
	runner.active.Wait()
	if active.Load() != 1 {
		t.Fatal("released before acceptance")
	}
	runner.consume(result)
	if active.Load() != 0 {
		t.Fatal("activity leaked")
	}
	runner.ports.BeginActivity = func() (func(), bool) { return nil, false }
	runner.execute(ExecutionRequest{Project: "project", RunID: "blocked"})
	runner.handleWake() // Fenced scan must not touch the uninitialized owner.
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if len(runner.dispatch) != 0 {
		t.Fatal("fenced runner dispatched")
	}

}
