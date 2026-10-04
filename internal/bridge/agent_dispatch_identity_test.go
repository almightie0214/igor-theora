package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestExecutionDispatchNeverReactivatesIdentity(t *testing.T) {
	rt := &agentRuntime{dispatches: make(map[flow.ExecutionDispatch]context.CancelFunc)}
	q := flow.ExecutionRequest{Project: "project", Goal: "goal", Task: "task", RunID: "execution"}
	first, done, err := rt.trackDispatch(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.trackDispatch(t.Context(), q); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatal("duplicate live executor admitted", err)
	}
	select {
	case <-first.Done():
		t.Fatal("duplicate registration canceled original executor")
	default:
	}
	done()
	if _, _, err := rt.trackDispatch(t.Context(), q); !errors.Is(err, flow.ErrStaleRun) {
		t.Fatal("terminated execution reactivated", err)
	}
	q.RunID = "new-execution"
	_, newDone, err := rt.trackDispatch(t.Context(), q)
	if err != nil {
		t.Fatal("new execution rejected", err)
	}
	newDone()
	rt.Stop()
}

func TestStartReplayDoesNotDispatchActiveExecution(t *testing.T) {
	api, rt, command, original, _ := completedStartRecoveryFixture(t)
	session := developmentSession{rt: rt, config: DevelopmentSessionConfig{API: api.config}}
	changed := session.signal.observe()
	receipt, err := session.startExecution(t.Context(), api.flowCaller(), command)
	if err != nil || receipt.CommandID != original.CommandID || receipt.ScopeRevision != original.ScopeRevision {
		t.Fatal("Start replay lost original receipt", receipt, err)
	}
	select {
	case <-changed:
		t.Fatal("exact Start replay dispatched execution")
	default:
	}
}
