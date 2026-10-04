package flow

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerTransientOwnerFailurePreservesAcceptedStart(t *testing.T) {
	for _, phase := range []string{"replay", "prepare"} {
		t.Run(phase, func(t *testing.T) { assertRunnerRecoveryAfterFault(t, phase) })
	}
}

func assertRunnerRecoveryAfterFault(t *testing.T, phase string) {
	t.Helper()
	oldRoot, old, db, policy := callWaitFixture(t)
	oldRoot.Shutdown()
	r, err := Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var failed atomic.Bool
	failed.Store(true)
	fault := errors.New("temporary owner storage fault")
	started := make(chan ExecutionRequest, 1)
	ports := ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) {
			return WorkAgentRegistry{Project: old.Project, Revision: 1, Digest: [32]byte{1}}, nil
		},
		Reconcile: func(context.Context, ProjectKey) error {
			if phase == "replay" && failed.Load() {
				return fault
			}
			return nil
		},
		Prepare: func(context.Context, WorkRequirement) (ExecutionResources, error) {
			if phase == "prepare" && failed.Load() {
				return ExecutionResources{}, fault
			}
			return ExecutionResources{}, nil
		},
		Execute: func(ctx context.Context, q ExecutionRequest) (SettleCommand, error) {
			started <- q
			<-ctx.Done()
			return SettleCommand{}, nil
		},
	}
	runner, err := StartExecutionRunner(ctx, r, old.Project, ports)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	before, active, err := runner.currentExecution()
	if err != nil || !active {
		t.Fatal("accepted Start missing", before, active, err)
	}
	select {
	case err := <-runner.Errors():
		if !errors.Is(err, fault) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("fault was not reported", ctx.Err())
	}
	assertRunnerStartPreserved(t, runner, before)
	failed.Store(false)
	runner.Wake()
	select {
	case next := <-started:
		assertResumedIdentity(t, old, ClaimReceipt{Request: &next}, nil)
		assertCount(t, db.QueryRow(`SELECT retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, old.Project, old.WorkflowRun, old.WorkUnit), 0, "infrastructure fault consumed semantic retry")
	case err := <-runner.Errors():
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("same Start did not recover", ctx.Err())
	}
}

func assertRunnerStartPreserved(t *testing.T, runner *ExecutionRunner, before ExecutionScopeReceipt) {
	t.Helper()
	after, active, err := runner.currentExecution()
	if err != nil || !active || before.CommandID != after.CommandID || before.Revision != after.Revision {
		t.Fatal("infrastructure fault changed Start", before, after, active, err)
	}
}
