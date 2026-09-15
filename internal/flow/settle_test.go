package flow

import (
	"context"
	"crypto/sha256"
	"errors"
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
