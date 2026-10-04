package flow

import (
	"context"
	"testing"
)

func TestRunnerPausedReopenPreservesAcceptedStart(t *testing.T) {
	oldRoot, old, db, policy := callWaitFixture(t)
	scope := mustExecutionScope(t, oldRoot, old.Project)
	caller := claimFixtureCaller(old.Project)
	pause := SetExecutionPausedCommand{Project: old.Project, CommandID: "pause-before-reopen", ExpectedScopeRevision: scope.Revision, Paused: true, Reason: "pause admission"}
	if _, err := oldRoot.SetExecutionPaused(t.Context(), caller, pause); err != nil {
		t.Fatal(err)
	}
	oldRoot.Shutdown()
	r, err := Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	runner := pausedRunnerFixture(t, r, old.Project)
	// Exercise the same startup wake that previously classified paused
	// admission as quiescent, including repeated wakes while still paused.
	for range 2 {
		runner.handleWake()
	}
	assertRunnerStartPreserved(t, runner, scope)
	assertCount(t, db.QueryRow(`SELECT count(*) FROM flow_executions WHERE project=?`, old.Project), 1, "paused startup dispatched a replacement")
	pause.CommandID, pause.ExpectedRevision, pause.Paused = "unpause-after-reopen", 1, false
	if _, err = r.SetExecutionPaused(t.Context(), caller, pause); err != nil {
		t.Fatal(err)
	}
	next, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: old.Project, CommandID: "fresh-after-unpause"})
	assertResumedIdentity(t, old, next, err)
	assertRunnerStartPreserved(t, runner, scope)
	assertCount(t, db.QueryRow(`SELECT retry_count FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, old.Project, old.WorkflowRun, old.WorkUnit), 0, "pause/restart consumed semantic retry")
}

func pausedRunnerFixture(t *testing.T, r Root, project ProjectKey) *ExecutionRunner {
	t.Helper()
	return &ExecutionRunner{root: r, project: project, ctx: t.Context(), wake: make(chan struct{}, 1), errors: make(chan error, 1), ports: ExecutionRunnerPorts{
		Registry: func(context.Context, ProjectKey) (WorkAgentRegistry, error) { return runnerRegistry(project), nil },
		// Pause blocks claim admission; reading a candidate's resource scope is
		// allowed. The test above asserts no replacement execution is created.
		Prepare: func(context.Context, WorkRequirement) (ExecutionResources, error) { return ExecutionResources{}, nil },
	}}
}
