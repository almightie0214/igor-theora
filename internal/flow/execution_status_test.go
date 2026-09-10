package flow

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestExecutionStatusResultAndAdmission(t *testing.T) {
	for _, reason := range []string{"context_capacity_exceeded", "admission_failed", "budget_exhausted", "effect_unknown"} {
		t.Run(reason, func(t *testing.T) {
			r, b, claim := executionStatusFixture(t, reason)
			ctx := context.Background()
			counts := queryCounts(t, r)
			got, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 100)
			if err != nil || len(got.Runs) != 1 {
				t.Fatal(got, err)
			}
			detail, err := r.QueryRunDetail(ctx, b.Project, b.ID, claim.Request.RunID)
			if err != nil || got.Runs[0].Result == nil || *got.Runs[0].Result != *detail.Run.Result {
				t.Fatal(got, detail, err)
			}
			if got.Runs[0].Result.Reason != reason || got.Runtime.Tasks[claim.Request.Task] == TaskFailed {
				t.Fatal(got)
			}
			raw, _ := json.Marshal(got)
			for _, secret := range []string{claim.Request.ClaimToken, "private-checkpoint", "private-budget"} {
				if strings.Contains(string(raw), secret) {
					t.Fatal("private result leaked")
				}
			}
			if counts != queryCounts(t, r) {
				t.Fatal("query mutated lifecycle")
			}
		})
	}
}

func executionStatusFixture(t *testing.T, reason string) (Root, GoalBundle, ClaimReceipt) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryExecution(ctx, b.Project, b.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Admission[b.Tasks[0].ID]) == 0 || before.Admission[b.Tasks[0].ID][0].Code != "execution_policy_required" {
		t.Fatal(before.Admission)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	result := successResult(*claim.Request)
	result.Class, result.Reason, result.Outputs = "parked", reason, nil
	result.Checkpoint, result.BudgetEvidence = []byte("private-checkpoint"), "private-budget"
	if reason == "budget_exhausted" {
		result.Class = reason
	}
	if reason == "effect_unknown" {
		result.Class, result.EffectState = reason, "unknown"
	}
	if _, err = r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	return r, b, claim
}
