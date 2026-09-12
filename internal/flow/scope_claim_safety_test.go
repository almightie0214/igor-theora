package flow

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func approveUntil(t *testing.T, r Root, b GoalBundle, id string, tasks ...TaskID) ExecutionScopeReceipt {
	t.Helper()
	request := ScopePreviewRequest{Project: b.Project, Selection: scopeUntil(DecisionSnapshot{Bundle: b}, tasks...)}
	receipt, err := r.ApproveExecutionScope(context.Background(), scopeApprovalDraft(t, r, request, id))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func scopeClaim(t *testing.T, r Root, b GoalBundle, id string) ClaimReceipt {
	t.Helper()
	receipt, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: id, ReplayClass: ReplaySideEffectFree})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func settleScopeTask(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	material, err := r.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "settle-"+q.RunID, "result-"+q.RunID
	result.Outcome = material.Node.Outcomes[0]
	result.Outputs = nil
	if _, err = r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
}

func TestScopeClaimEndpointCompletionRace(t *testing.T) {
	r, b := previewFixture(t)
	approvePolicyFixture(t, r, b.Project)
	approved := approveUntil(t, r, b, "until-f", "f")
	var endpoint ExecutionRequest
	for i := 0; i < 6; i++ {
		claim := scopeClaim(t, r, b, fmt.Sprint("run-", i))
		if claim.Request == nil || claim.Request.Task == "g" || claim.Request.ScopeRevision != approved.Revision {
			t.Fatal(claim)
		}
		if claim.Request.Task == "f" {
			endpoint = *claim.Request
			break
		}
		settleScopeTask(t, r, *claim.Request)
	}
	if endpoint.Task != "f" {
		t.Fatal("endpoint not reached")
	}
	// A generic Task's settlement is its template completion transaction, the same
	// dependency transition exposed by exact Publish Integration confirmation.
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		<-start
		c := successResult(endpoint)
		c.CommandID, c.ResultID = "settle-f", "result-f"
		c.Outputs = nil
		_, err := r.Settle(context.Background(), c)
		done <- err
	}()
	close(start)
	racing := scopeClaim(t, r, b, "completion-race")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if racing.Request != nil {
		t.Fatal("successor escaped scope", racing)
	}
	after := scopeClaim(t, r, b, "after-completion")
	if after.Request != nil || after.Reason != "execution_scope_excluded" {
		t.Fatal(after)
	}
	query, err := r.QueryRuntime(context.Background(), b.Project, b.ID)
	if err != nil || query.Snapshot.Nodes["g"].State != NodePending || len(query.Frontier.Ready) != 1 {
		t.Fatal(query, err)
	}
}

func TestScopeClaimFrozenNewGoalAndRevisionReplacement(t *testing.T) {
	r, b := previewFixture(t)
	approveClaimFixture(t, r, b.Project)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "new-goal", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	if got := scopeClaim(t, r, other, "new-business"); got.Request != nil || got.Reason != "execution_scope_excluded" {
		t.Fatal(got)
	}
	first := scopeClaim(t, r, b, "a")
	if first.Request == nil {
		t.Fatal(first)
	}
	approveUntil(t, r, b, "only-branch-d", "d")
	replay := scopeClaim(t, r, b, "a")
	if !replay.Replayed || !reflect.DeepEqual(first.Request, replay.Request) {
		t.Fatal(replay)
	}
	settleScopeTask(t, r, *first.Request)
	next := scopeClaim(t, r, b, "b")
	if next.Request == nil || next.Request.Task != "b" || next.Request.ScopeRevision != 2 {
		t.Fatal(next)
	}
	settleScopeTask(t, r, *next.Request)
	next = scopeClaim(t, r, b, "d")
	if next.Request == nil || next.Request.Task != "d" {
		t.Fatal(next)
	}
	settleScopeTask(t, r, *next.Request)
	r = reopenScopeStore(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if got := scopeClaim(t, r, b, "after-reopen"); got.Request != nil || got.Reason != "execution_scope_excluded" {
		t.Fatal(got)
	}
}

func TestScopeClaimPolicySnapshotAndZeroBudget(t *testing.T) {
	r, b, caller, _ := controlFixture(t)
	ctx := context.Background()
	first := scopeClaim(t, r, b, "first")
	if first.Request == nil || first.Request.ExecutionPolicy.Revision != 1 {
		t.Fatal(first)
	}
	policy := first.Request.ExecutionPolicy
	limits := policy.Limits.detached()
	limits.Budget.InputTokens = policyValue(0)
	_, err := r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "zero", ExpectedRevision: 1, Limits: limits, Reason: "stop consumption"})
	if err != nil {
		t.Fatal(err)
	}
	blocked := scopeClaim(t, r, b, "zero-claim")
	if blocked.Request != nil || blocked.Reason != "execution_budget_exhausted" {
		t.Fatal(blocked)
	}
	replay := scopeClaim(t, r, b, "first")
	if !reflect.DeepEqual(first.Request, replay.Request) {
		t.Fatal("policy snapshot rewritten")
	}
	if _, err = r.ReadClaimMaterial(ctx, *first.Request); err != nil {
		t.Fatal(err)
	}
	forged := *first.Request
	forged.ScopeRevision++
	if _, err = r.ReadClaimMaterial(ctx, forged); err == nil {
		t.Fatal("forged admission authenticated")
	}
}
