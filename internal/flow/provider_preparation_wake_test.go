package flow

import (
	"reflect"
	"testing"
	"time"
)

func TestTaskStartContinuesSettledProviderRefusal(t *testing.T) {
	r, bundle, q := providerRefusalFixture(t)
	ctx := t.Context()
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

func TestTaskStartKeepsProviderRefusalBlockedWithoutReadiness(t *testing.T) {
	r, bundle, q := providerRefusalFixture(t)
	blocked, err := r.StartExecution(t.Context(), ownerWakeCaller(q), providerStartCommand(t, r, q, "provider-not-ready", false))
	if err != nil || len(blocked.Sources) != 0 || len(blocked.SourceBlockers) != 1 || blocked.SourceBlockers[0].Run != q.RunID {
		t.Fatal("missing Studio readiness did not remain a per-source blocker", blocked, err)
	}
	if claim, err := r.Claim(t.Context(), ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "blocked"}); err != nil || claim.Request != nil {
		t.Fatal("blocked provider source became claimable", claim, err)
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
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute, Now: time.Now}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, bundle.Project)
	first, err := r.Claim(ctx, ClaimCommand{Project: bundle.Project, Goal: bundle.ID, CommandID: "first"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	settleProviderRefusal(t, r, *first.Request)
	return r, bundle, *first.Request
}

func TestProjectStartContinuesReadyProviderSibling(t *testing.T) {
	r, bundle, caller := scopedControlFixture(t)
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(t.Context(), PublishCommand{Project: bundle.Project, CommandID: "publish-provider-sibling", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	request := ScopePreviewRequest{Project: bundle.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "approve-provider-project")); err != nil {
		t.Fatal(err)
	}
	claims := make([]ExecutionRequest, 0, 2)
	for i := range 2 {
		receipt, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: bundle.Project, CommandID: "provider-claim-" + string(rune('0'+i))})
		if err != nil || receipt.Request == nil {
			t.Fatal(receipt, err)
		}
		claims = append(claims, *receipt.Request)
		settleProviderRefusal(t, r, *receipt.Request)
	}
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: bundle.Project}, StartExact)
	command := startCommand(preview, "start-provider-project")
	command.ContinuationReadyRuns = map[string]bool{claims[0].RunID: true, claims[1].RunID: false}
	start, err := r.StartExecution(t.Context(), caller, command)
	if err != nil || len(start.Sources) != 1 || start.Sources[0].Run != claims[0].RunID || len(start.SourceBlockers) != 1 || start.SourceBlockers[0].Run != claims[1].RunID {
		t.Fatal("blocked provider source prevented independent sibling", start, err)
	}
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
	command.ContinuationReadyRuns = map[string]bool{q.RunID: false}
	if ready {
		command.ContinuationReadyRuns[q.RunID] = true
	}
	return command
}
