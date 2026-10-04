package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestReplacementContinuation(t *testing.T) {
	for _, path := range []string{"reopen", "expiry", "retryable"} {
		for _, safety := range []string{"safe", "unknown", "exhausted"} {
			t.Run(path+"/"+safety, func(t *testing.T) { testReplacementContinuation(t, path, safety) })
		}
	}
}

func testReplacementContinuation(t *testing.T, path, safety string) {
	ctx := context.Background()
	dbPath := storePath(t)
	r, err := Open(ctx, fileDatabase(t, dbPath))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	maxRetries := 1
	if safety == "exhausted" {
		maxRetries = 0
	}
	b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: maxRetries, OnExhausted: ExhaustedPark}
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	policy := RuntimePolicy{Now: func() time.Time { return now }}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "r1", ReplayClass: ReplaySideEffectFree}
	first, err := r.Claim(ctx, claim)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	result := successResult(*first.Request)
	result.Class, result.Outputs = "budget_exhausted", nil
	result.Checkpoint, result.RemainingWork, result.BudgetEvidence = []byte("C"), "W", "B0"
	result.ReplayClass = ReplaySideEffectFree
	joinExecutionFixture(t, r, result.Project, result.RunID)
	settled, err := r.Settle(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	resume := ResumeParkedCommand{Project: b.Project, CommandID: "resume", ExpectedRun: first.Request.RunID, BudgetReference: "B1"}
	resumed, err := r.ResumeParked(ctx, resume)
	if err != nil {
		t.Fatal(err)
	}
	claim.CommandID = "r2"
	if safety == "unknown" {
		claim.ReplayClass = ReplayUnknown
	}
	second, err := r.Claim(ctx, claim)
	if err != nil || second.Request == nil {
		t.Fatal(second, err)
	}
	if second.Request.ContinuationRun != first.Request.RunID {
		t.Fatal("lost authenticated resume lineage")
	}
	assertContinuationBinding(t, *second.Request, "C", "W", "B1")
	r = replaceContinuationRun(t, r, dbPath, policy, &now, path, claim, second)
	assertContinuationReplays(t, r, claim, second, resume, resumed, result, settled)
	assertReplacementAdmission(t, r, claim, second, safety, path)
}

func assertReplacementAdmission(t *testing.T, r Root, claim ClaimCommand, second ClaimReceipt, safety, path string) {
	t.Helper()
	ctx := context.Background()
	claim.CommandID = "r3"
	third, err := r.Claim(ctx, claim)
	if err != nil {
		t.Fatal(err)
	}
	var used int
	if err = r.store.db.QueryRow("SELECT retry_count FROM flow_work_progress WHERE id=?", second.Request.WorkUnit).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if path != "retryable" {
		assertNonFailureContinuation(t, second, third, used, path)
		return
	}
	if safety != "safe" {
		if third.Request != nil || used != 0 {
			t.Fatal(third, used)
		}
		_, err = r.ResumeParked(ctx, ResumeParkedCommand{Project: claim.Project, CommandID: "denied", ExpectedRun: second.Request.RunID, BudgetReference: "B2"})
		if !errors.Is(err, ErrResumeDenied) {
			t.Fatal(err)
		}
		return
	}
	if third.Request == nil || third.Request.RunID == second.Request.RunID || used != 1 {
		t.Fatal(third, used)
	}
	if !reflect.DeepEqual(third.Request.ReplacedRuns, []string{second.Request.RunID}) || third.Request.ContinuationRun != second.Request.ContinuationRun {
		t.Fatal("replacement accounting lineage lost or park lineage changed")
	}
	assertContinuationBinding(t, *third.Request, "C", "W", "B1")
	assertNewContinuation(t, r, *third.Request)
}

func assertNonFailureContinuation(t *testing.T, second, third ClaimReceipt, used int, path string) {
	t.Helper()
	if used != 0 {
		t.Fatal("executor lifetime consumed a semantic retry", used)
	}
	if path == "expiry" {
		if third.Request != nil {
			t.Fatal("elapsed time replaced a live execution", third)
		}
		return
	}
	assertResumedIdentity(t, *second.Request, third, nil)
	assertContinuationBinding(t, *third.Request, "C", "W", "B1")
}

func assertContinuationReplays(t *testing.T, r Root, claim ClaimCommand, second ClaimReceipt, resume ResumeParkedCommand, resumed ResumeReceipt, result SettleCommand, settled SettleReceipt) {
	t.Helper()
	ctx := context.Background()
	var err error
	before := continuationHistory(t, r)
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	oldClaim, err := r.Claim(ctx, claim)
	if err != nil || !reflect.DeepEqual(oldClaim.Request, second.Request) || !oldClaim.Replayed {
		t.Fatal(oldClaim, err)
	}
	oldResume, err := r.ResumeParked(ctx, resume)
	if err != nil || oldResume != resumed {
		t.Fatal(oldResume, err)
	}
	oldResult, err := r.Settle(ctx, result)
	if err != nil || !reflect.DeepEqual(oldResult, settled) {
		t.Fatal(oldResult, err)
	}
	if after := continuationHistory(t, r); before != after {
		t.Fatal("history changed on replay")
	}
}

func replaceContinuationRun(t *testing.T, r Root, dbPath string, policy RuntimePolicy, now *time.Time, path string, claim ClaimCommand, second ClaimReceipt) Root {
	t.Helper()
	ctx := context.Background()
	var err error
	if path == "retryable" {
		failure := successResult(*second.Request)
		failure.CommandID, failure.ResultID = "failure-r2", "failure-r2"
		failure.Class, failure.Outputs, failure.ReplayClass = "retryable_failure", nil, claim.ReplayClass
		joinExecutionFixture(t, r, failure.Project, failure.RunID)
		receipt, e := r.Settle(ctx, failure)
		if e != nil {
			t.Fatal(e)
		}
		replay, e := r.Settle(ctx, failure)
		if e != nil || !reflect.DeepEqual(receipt, replay) {
			t.Fatal(replay, e)
		}
	} else if path == "reopen" {
		if err = r.store.db.Close(); err != nil {
			t.Fatal(err)
		}
		r, err = Open(ctx, fileDatabase(t, dbPath))
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Initialize(ctx, policy); err != nil {
			t.Fatal(err)
		}
	} else {
		*now = now.Add(time.Minute)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if path == "reopen" {
		approveClaimFixture(t, r, claim.Project)
	}
	return r
}

func assertNewContinuation(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	result := successResult(q)
	result.CommandID, result.ResultID = "new-checkpoint", "new-checkpoint"
	result.Class, result.Outputs = "budget_exhausted", nil
	result.Checkpoint, result.RemainingWork, result.BudgetEvidence = []byte("C2"), "W2", "B1"
	result.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: q.Project, CommandID: "resume-new", ExpectedRun: q.RunID, BudgetReference: "B2"}); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "r4", ReplayClass: ReplaySideEffectFree})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	assertContinuationBinding(t, *next.Request, "C2", "W2", "B2")
}

func assertContinuationBinding(t *testing.T, q ExecutionRequest, checkpoint, remaining, budget string) {
	t.Helper()
	if string(q.Checkpoint) != checkpoint || q.RemainingWork != remaining || q.BudgetReference != budget {
		t.Fatalf("lost continuation: %+v", q)
	}
}

// Capture immutable evidence as well as retry accounting across recovery/replay.
func continuationHistory(t *testing.T, r Root) string {
	t.Helper()
	var history string
	err := r.store.db.QueryRow(`SELECT json_object('runs',(SELECT json_group_array(json_object('id',id,'result',hex(result),'checkpoint',hex(checkpoint))) FROM flow_execution_records),'events',(SELECT json_group_array(hex(evidence)) FROM flow_events),'receipts',(SELECT json_group_array(hex(result_identity)) FROM flow_receipts),'retries',(SELECT sum(retry_count) FROM flow_work_progress))`).Scan(&history)
	if err != nil {
		t.Fatal(err)
	}
	return history
}
