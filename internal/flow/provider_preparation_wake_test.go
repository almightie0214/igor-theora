package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestTaskWakeContinuesSettledProviderRefusal(t *testing.T) {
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
	if _, err := r.RequestExecutionWake(ctx, ownerWakeCaller(q), providerWakeCommand(t, r, q, "provider-not-ready", false)); !errors.Is(err, ErrResumeDenied) {
		t.Fatal("missing Studio readiness resumed provider work", err)
	}
	wake, err := r.RequestExecutionWake(ctx, ownerWakeCaller(q), providerWakeCommand(t, r, q, "provider-wake", true))
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "second"})
	if err != nil || second.Request == nil || second.Request.RunID == q.RunID || second.Request.ContinuationRun != q.RunID {
		t.Fatal("operator wake did not continue exact model work", second, err)
	}
	if replay, err := r.RequestExecutionWake(ctx, ownerWakeCaller(q), providerWakeCommand(t, r, q, "provider-wake", true)); err != nil || !reflect.DeepEqual(replay, wake) {
		t.Fatal("wake response replay changed", replay, wake)
	}
}

func providerWakeCommand(t *testing.T, r Root, q ExecutionRequest, id string, ready bool) ExecutionWakeCommand {
	t.Helper()
	control, err := r.QueryExecutionControl(t.Context(), ownerWakeCaller(q), q.Project)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	return ExecutionWakeCommand{Project: q.Project, Goal: q.Goal, Task: q.Task, CommandID: id, ProviderReady: ready,
		ExpectedRevision: lineageTask(bundle, q.Task).Graph.Revision, ExpectedScopeRevision: control.ScopeRevision, ExpectedControlRevision: control.Control.Revision}
}
