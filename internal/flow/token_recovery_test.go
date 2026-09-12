package flow

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenRecoveryUsesFlowRetryAndPreservesCheckpoint(t *testing.T) {
	root, q := allocationFixture(t)
	r, _ := flowAllocationRequest(t, root, q, 0)
	a := budgetplan.Assessment{Request: r.ID, State: "recovery_required", Evidence: []string{"context checkpoint"}, Recovery: "reconstruct the context; preserve the written source"}
	grant, err := root.AllocateTokens(context.Background(), q, r, a, allocationTestGuard)
	if err != nil || grant.Added != 0 {
		t.Fatal(grant, err)
	}
	c := successResult(q)
	c.ReplayClass = ReplaySideEffectFree
	c.Class, c.Outputs, c.Outcome = "budget_exhausted", nil, ""
	c.TokenAssessment, c.Checkpoint, c.RemainingWork = r.ID, []byte("preserved checkpoint"), a.Recovery
	if _, err := root.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	next, err := root.Claim(context.Background(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "recover", ReplayClass: ReplaySideEffectFree})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	if next.Request.ContinuationRun != q.RunID || string(next.Request.Checkpoint) != string(c.Checkpoint) || next.Request.RemainingWork != c.RemainingWork || next.Request.BudgetReference != "" {
		t.Fatal(next.Request)
	}
}

func TestTokenRecoveryRejectsWorkerInventedGrant(t *testing.T) {
	root, q := allocationFixture(t)
	c := successResult(q)
	c.Class, c.Outputs, c.Outcome = "budget_exhausted", nil, ""
	c.TokenAssessment, c.Checkpoint = "worker-invented", []byte("checkpoint")
	if _, err := root.Settle(context.Background(), c); err == nil {
		t.Fatal("worker minted recovery authority")
	}
}
