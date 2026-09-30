package flow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRunDetailIdentityAndReadOnly(t *testing.T) {
	ctx := context.Background()
	r, b, q, secretResource := runDetailFixture(t)
	before := queryCounts(t, r)
	detail, err := r.QueryRunDetail(ctx, b.Project, b.ID, q.RunID)
	if err != nil || detail.Run.Run != q.RunID || detail.Run.Run == "" {
		t.Fatal(detail, err)
	}
	assertRunDetailSafe(t, detail, q.ClaimToken, secretResource)
	if _, err = r.QueryRunDetail(ctx, b.Project, "foreign", q.RunID); err == nil {
		t.Fatal("foreign Goal accepted")
	}
	if _, err = r.QueryRunDetail(ctx, "foreign", b.ID, q.RunID); err == nil {
		t.Fatal("foreign Project accepted")
	}
	if before != queryCounts(t, r) {
		t.Fatal("detail query mutated owner")
	}
	if err = r.SettleExecutionOperation(ctx, q, "process-agent-call", true); err != nil {
		t.Fatal(err)
	}
	assertRunDetailRetryHistory(t, r, b, q)
}

func runDetailFixture(t *testing.T) (Root, GoalBundle, ExecutionRequest, string) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: ExhaustedPark}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	secret := `C:\private\workspace\repository.git`
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree, Resources: map[WorkID]ExecutionResources{"n-a": {OperationKeys: []string{secret}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if ok, reserveErr := r.ReserveExecutionOperation(ctx, *claim.Request, "process-agent-call", secret); !ok || reserveErr != nil {
		t.Fatal(ok, reserveErr)
	}
	return r, b, *claim.Request, secret
}

func assertRunDetailSafe(t *testing.T, detail RunDetail, claimToken, secretResource string) {
	t.Helper()
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), claimToken) || strings.Contains(string(raw), secretResource) || len(detail.Operations) != 1 || detail.Operations[0].RequiredConfirmation != "exact_owner_receipt" {
		t.Fatal("private operation authority leaked or protection missing", string(raw))
	}
}

func assertRunDetailRetryHistory(t *testing.T, r Root, b GoalBundle, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	result := successResult(q)
	result.Class, result.Outputs, result.ReplayClass = "retryable_failure", nil, ReplaySideEffectFree
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "retry", ReplayClass: ReplaySideEffectFree})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	old, err := r.QueryRunDetail(ctx, b.Project, b.ID, q.RunID)
	if err != nil || old.Run.Run != q.RunID || old.Class != "retryable_failure" || len(old.Operations) != 0 {
		t.Fatal(old, err)
	}
	if old.Run.Result.DecisionReason != "retry_wait" {
		t.Fatal("lost historical retry decision", old.Run.Result)
	}
	current, err := r.QueryRunDetail(ctx, b.Project, b.ID, next.Request.RunID)
	if err != nil || current.Run.Run != next.Request.RunID || current.ResultID != "" || current.Run.Run == old.Run.Run {
		t.Fatal(current, err)
	}
}
