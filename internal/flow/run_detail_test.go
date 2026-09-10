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
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	b.Tasks[0].Graph.Nodes[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 1, OnExhausted: ExhaustedPark}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree})
	if err != nil {
		t.Fatal(err)
	}
	q := claim.Request
	before := queryCounts(t, r)
	detail, err := r.QueryRunDetail(ctx, b.Project, b.ID, q.RunID)
	if err != nil || detail.Run.Run != q.RunID || detail.Run.Ordinal != 1 {
		t.Fatal(detail, err)
	}
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), q.ClaimToken) {
		t.Fatal("claim authority leaked")
	}
	if _, err = r.QueryRunDetail(ctx, b.Project, "foreign", q.RunID); err == nil {
		t.Fatal("foreign Goal accepted")
	}
	if _, err = r.QueryRunDetail(ctx, "foreign", b.ID, q.RunID); err == nil {
		t.Fatal("foreign Project accepted")
	}
	if before != queryCounts(t, r) {
		t.Fatal("detail query mutated owner")
	}
	assertRunDetailRetryHistory(t, r, b, *q)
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
	if err != nil || old.Run.Ordinal != 1 || old.Class != "retryable_failure" {
		t.Fatal(old, err)
	}
	if old.Run.Result.DecisionReason != "retry_wait" {
		t.Fatal("lost historical retry decision", old.Run.Result)
	}
	current, err := r.QueryRunDetail(ctx, b.Project, b.ID, next.Request.RunID)
	if err != nil || current.Run.Ordinal != 2 || current.ResultID != "" || current.Run.Run == old.Run.Run {
		t.Fatal(current, err)
	}
}
