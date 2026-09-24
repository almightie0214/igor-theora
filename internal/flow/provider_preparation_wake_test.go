package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestTaskStartContinuesSettledProviderRefusal(t *testing.T) {
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	bundle := validBundle()
	if _, err := r.Publish(ctx, PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute, Now: time.Now}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, bundle.Project)
	first, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "first"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	q := *first.Request
	stopped := successResult(q)
	stopped.Class, stopped.EffectState, stopped.Reason = "parked", "settled", "model_capability_options_unavailable"
	stopped.Outcome, stopped.Outputs, stopped.Checkpoint = "", nil, []byte(`{}`)
	if _, err := r.Settle(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartExecution(ctx, ownerWakeCaller(q), providerStartCommand(t, r, q, "provider-not-ready", false)); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("missing Studio readiness resumed provider work", err)
	}
	startCommand := providerStartCommand(t, r, q, "provider-start", true)
	start, err := r.StartExecution(ctx, ownerWakeCaller(q), startCommand)
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "second"})
	if err != nil || second.Request == nil || second.Request.RunID == q.RunID || second.Request.ContinuationRun != q.RunID {
		t.Fatal("operator start did not continue exact model work", second, err)
	}
	if replay, err := r.StartExecution(ctx, ownerWakeCaller(q), startCommand); err != nil || !reflect.DeepEqual(replay, start) {
		t.Fatal("start response replay changed", replay, start)
	}
}

func providerStartCommand(t *testing.T, r Root, q ExecutionRequest, id string, ready bool) StartExecutionCommand {
	t.Helper()
	preview, err := r.PreviewExecutionStart(t.Context(), ownerWakeCaller(q), ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}})
	if err != nil {
		t.Fatal(err)
	}
	command := startCommand(preview, id)
	command.ProviderReady = ready
	return command
}
