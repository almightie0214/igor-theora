package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
	"time"
)

func settlementFixture(t *testing.T) (Root, ExecutionRequest) {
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
	approveClaimFixture(t, r, b.Project)
	c, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
	if err != nil {
		t.Fatal(err)
	}
	return r, *c.Request
}
func successResult(q ExecutionRequest) SettleCommand {
	p := []byte("accepted")
	return SettleCommand{Project: q.Project, CommandID: "settle", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "result", Class: "success", Outcome: "left", EffectState: "settled", ReplayClass: ReplayUnknown, Outputs: []ArtifactOutput{{Port: "out", Type: "text", Payload: p, Digest: sha256.Sum256(p)}}}
}
func TestSettlementAdvancesInput(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	receipt, err := r.Settle(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.RunID != q.RunID {
		t.Fatal(receipt)
	}
	next, err := r.Claim(context.Background(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if next.Request == nil || next.Request.Node != "n-b" || next.Request.Inputs["in"].ProducerRun != q.RunID {
		t.Fatal(next)
	}
}

func TestTaskCancellationSettlesAndStopsAtomically(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.Checkpoint = []byte(`{}`)
	c.RemainingWork = "review account blockers and explicitly request Task execution"

	settled, stopped, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable")
	if err != nil || settled.RunID != q.RunID || !stopped.Active || stopped.Target != (ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}) {
		t.Fatal(settled, stopped, err)
	}
	replayed, replayedStop, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable")
	if err != nil || !reflect.DeepEqual(settled, replayed) || !reflect.DeepEqual(stopped, replayedStop) {
		t.Fatal("cancellation replay changed", replayed, replayedStop, err)
	}
	detail, err := r.QueryRunDetail(t.Context(), q.Project, q.Goal, q.RunID)
	if err != nil || detail.Reason != "cancelled" || detail.Class != "parked" {
		t.Fatal("cancelled result missing", detail, err)
	}

	caller := ExecutionPolicyCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
	preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: stopped.Target})
	if err != nil {
		t.Fatal(err)
	}
	start := startCommand(preview, "explicit-account-resume")
	start.ContinuationReadyRuns = map[string]bool{q.RunID: true}
	receipt, err := r.StartExecution(t.Context(), caller, start)
	if err != nil || len(receipt.Sources) != 1 || receipt.Sources[0].Run != q.RunID {
		t.Fatal("explicit start did not bind cancelled source", receipt, err)
	}
}

func TestExplicitStartContinuesSettledRuntimeFailure(t *testing.T) {
	for _, reason := range []string{"runtime_source_missing", "waiting"} {
		t.Run(reason, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", reason, nil
			c.Checkpoint = []byte(`{}`)
			c.RemainingWork = "execute admitted NodeRun"
			if _, err := r.Settle(t.Context(), c); err != nil {
				t.Fatal(err)
			}

			caller := ExecutionPolicyCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "test"}
			preview, err := r.PreviewExecutionStart(t.Context(), caller, ExecutionStartPreviewRequest{Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}})
			if err != nil {
				t.Fatal(err)
			}
			start := startCommand(preview, "explicit-runtime-resume")
			start.ContinuationReadyRuns = map[string]bool{q.RunID: true}
			receipt, err := r.StartExecution(t.Context(), caller, start)
			if err != nil || len(receipt.Sources) != 1 || receipt.Sources[0].Run != q.RunID {
				t.Fatal("explicit start did not bind the settled runtime failure", receipt, err)
			}
			next, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "runtime-continuation"})
			if err != nil || next.Request == nil || next.Request.ContinuationRun != q.RunID {
				t.Fatal("runtime continuation was not claimable", next, err)
			}
		})
	}
}

func TestTaskCancellationRejectsStaleClaimWithoutHold(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.ClaimToken = "stale"
	c.RemainingWork = "review account blockers"
	if _, _, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable"); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
	hold, err := r.queryExecutionTarget(t.Context(), target)
	if err != nil || hold.Hold.Active {
		t.Fatal("stale cancellation installed a hold", hold, err)
	}
}

func TestTaskCancellationFailureRollsBackResultAndHold(t *testing.T) {
	r, q := settlementFixture(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_task_cancel BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'task-cancel-%' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "cancelled", nil
	c.RemainingWork = "review account blockers"
	if _, _, err := r.SettleTaskCancellation(t.Context(), c, "account unavailable"); err == nil {
		t.Fatal("injected cancellation write succeeded")
	}
	target := ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task}
	query, err := r.queryExecutionTarget(t.Context(), target)
	if err != nil || query.Hold.Active {
		t.Fatal("failed cancellation left a hold", query, err)
	}
	var result []byte
	if err = r.store.db.QueryRow(`SELECT result FROM flow_runs WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("failed cancellation settled the run", err)
	}
}

func TestSettlementRejectsDivergentWorkStopProjection(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", "work_blocked", nil
	c.RemainingWork = "different continuation"
	c.Stop = &WorkStop{Reason: "input unavailable", Completed: []string{}, Remaining: []string{"finish work"}, Evidence: []string{"source:input"}, ResumeCondition: "input is supplied", NextAction: "supply input"}
	if _, err := r.Settle(t.Context(), c); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("divergent stop accepted", err)
	}
}

func TestSettlementRejectsParkReasonWithoutWorkStop(t *testing.T) {
	for _, reason := range []string{"work_blocked", "missing_prerequisite"} {
		t.Run(reason, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			c.Class, c.Outcome, c.Reason, c.Outputs = "parked", "", reason, nil
			if _, err := r.Settle(t.Context(), c); !errors.Is(err, ErrInvalidResult) {
				t.Fatal("park reason without stop accepted", err)
			}
		})
	}
}

func TestCanonicalResultPreservesEmptyWorkStopCompleted(t *testing.T) {
	c := canonicalResult(SettleCommand{Stop: &WorkStop{Completed: []string{}}})
	if c.Stop.Completed == nil {
		t.Fatal("explicit empty completed list became nil")
	}
}
