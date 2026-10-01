package flow

import (
	"reflect"
	"testing"
	"time"
)

func TestTaskStartRejectsSessionFromOtherWorkflow(t *testing.T) {
	r, _, q := providerRefusalFixture(t)
	ctx := t.Context()
	startCommand := providerStartCommand(t, r, q, "provider-start", true)
	startCommand.SessionRecovery[q.RunID] = SessionRecoveryEvidence{WorkflowRun: "another-workflow", Session: "session"}
	start, err := r.StartExecution(ctx, ownerWakeCaller(q), startCommand)
	if err != nil || len(start.Sources) != 0 || len(start.SourceBlockers) != 0 {
		t.Fatal("foreign workflow Session became continuation", start, err)
	}
	if replay, err := r.StartExecution(ctx, ownerWakeCaller(q), startCommand); err != nil || !reflect.DeepEqual(replay, start) {
		t.Fatal("start response replay changed", replay, start)
	}
}

func TestTaskStartFallsBackFreshWithoutReadiness(t *testing.T) {
	r, _, q := providerRefusalFixture(t)
	start, err := r.StartExecution(t.Context(), ownerWakeCaller(q), providerStartCommand(t, r, q, "provider-not-ready", false))
	if err != nil || len(start.Sources) != 0 || len(start.SourceBlockers) != 0 || start.Disposition != StartAccepted {
		t.Fatal("missing Studio readiness blocked fresh Start", start, err)
	}
}

func providerRefusalFixture(t *testing.T) (Root, GoalBundle, ExecutionRequest) {
	t.Helper()
	ctx := t.Context()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	bundle := validBundle()
	if _, err := r.Publish(ctx, PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute, Now: time.Now}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, bundle.Project)
	first, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "first"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	settleProviderRefusal(t, r, *first.Request)
	scope := mustExecutionScope(t, r, bundle.Project)
	if err := r.AbortExecutionStart(t.Context(), bundle.Project, scope.CommandID, nil); err != nil {
		t.Fatal(err)
	}
	return r, bundle, *first.Request
}

func settleProviderRefusal(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	stopped := successResult(q)
	stopped.CommandID, stopped.ResultID = "settle-provider-"+q.RunID, "provider-result-"+q.RunID
	stopped.Class, stopped.EffectState, stopped.Reason = "parked", "settled", "cancelled"
	stopped.Outcome, stopped.Outputs, stopped.Checkpoint = "", nil, []byte(`{}`)
	if _, err := r.Settle(t.Context(), stopped); err != nil {
		t.Fatal(err)
	}
}

func providerStartCommand(t *testing.T, r Root, q ExecutionRequest, id string, ready bool) StartExecutionCommand {
	t.Helper()
	preview, err := r.PreviewExecutionStart(t.Context(), ownerWakeCaller(q), ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}})
	if err != nil {
		t.Fatal(err)
	}
	command := startCommand(preview, id)
	command.SessionRecovery = map[string]SessionRecoveryEvidence{}
	if ready {
		command.SessionRecovery[q.RunID] = sessionRecoveryForTest(t, r, q.RunID)
	}
	return command
}
