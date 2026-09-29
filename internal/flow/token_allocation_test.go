package flow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func allocationFixture(t *testing.T) (Root, ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	b.Tasks[0].Workflow.Units[0].Policy.MaxRetries = 1
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	return r, *claim.Request
}

func flowAllocationRequest(t *testing.T, root Root, q ExecutionRequest, used uint64) (budgetplan.Request, budgetplan.Assessment) {
	t.Helper()
	p := budgetplan.Policy{Reference: "automatic-node-policy", Supervisor: "crew-budget-contract"}
	allocation, err := root.TokenAllocation(context.Background(), q, "scope-account", p)
	if err != nil {
		t.Fatal(err)
	}
	r := budgetplan.Request{Allocation: allocation, Observation: budgetplan.Observation{Account: "scope-account", Run: "studio-run", Meter: budgetplan.Digest(used), Work: "same-checkpoint", Used: &used}}
	r.ID = r.Identity()
	a := budgetplan.Assessment{Request: r.ID, State: "advancing", Evidence: []string{"source"}, Plan: "remaining work", Remaining: []budgetplan.WorkEstimate{{Work: "validate", Basis: "two calls", Calls: 2, InputPerCall: 12000, OutputPerCall: 6000}}, Margin: 4000, MarginBasis: "repair uncertainty", Assumptions: "complete inputs", Confidence: "medium"}
	return r, a
}

func TestTokenAllocationAtomicReplayAndNextOverrun(t *testing.T) {
	root, q := allocationFixture(t)
	r, a := flowAllocationRequest(t, root, q, 0)
	const duplicates = 4
	results := make(chan budgetplan.Grant, duplicates)
	var wg sync.WaitGroup
	for range duplicates {
		wg.Go(func() {
			g, err := root.AllocateTokens(context.Background(), q, r, a, allocationTestGuard)
			if err != nil {
				t.Error(err)
			}
			results <- g
		})
	}
	wg.Wait()
	close(results)
	for g := range results {
		if g.Allocation.Total != 40000 || g.Allocation.Position != 1 {
			t.Fatal(g)
		}
	}
	next, advice := flowAllocationRequest(t, root, q, 52000)
	if next.ID == r.ID {
		t.Fatal("same checkpoint collapsed new overrun")
	}
	g, err := root.AllocateTokens(context.Background(), q, next, advice, allocationTestGuard)
	if err != nil || g.Added != 52000 || g.Allocation.Total != 92000 {
		t.Fatal(g, err)
	}
	// A lost response replay returns the original receipt, never a second grant.
	replay, err := root.AllocateTokens(context.Background(), q, r, a, allocationTestGuard)
	if err != nil || replay.Allocation.Total != 40000 {
		t.Fatal(replay, err)
	}
	current, _ := flowAllocationRequest(t, root, q, 52000)
	if current.Allocation.Position != 2 || current.Allocation.Total != 92000 {
		t.Fatal(current)
	}
}

func TestTokenAllocationIsolatesWorkflowsSharingAccount(t *testing.T) {
	root, _, _ := projectTwoGoals(t)
	first, err := root.ClaimProject(context.Background(), ProjectClaimCommand{Project: "project", CommandID: "first-workflow"})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	second, err := root.ClaimProject(context.Background(), ProjectClaimCommand{Project: "project", CommandID: "second-workflow"})
	if err != nil || second.Request == nil || second.Request.WorkflowRun == first.Request.WorkflowRun {
		t.Fatal(second, err)
	}
	for _, request := range []ExecutionRequest{*first.Request, *second.Request} {
		allocation, assessment := flowAllocationRequest(t, root, request, 0)
		grant, err := root.AllocateTokens(context.Background(), request, allocation, assessment, allocationTestGuard)
		if err != nil || grant.Allocation.Position != 1 {
			t.Fatal(request.WorkflowRun, grant, err)
		}
	}
}

func TestTokenAllocationRejectsStaleAdviceAndDeadClaim(t *testing.T) {
	root, q := allocationFixture(t)
	r, a := flowAllocationRequest(t, root, q, 0)
	stale, staleAdvice := r, a
	stale.Observation.Work = "changed-work"
	stale.ID = stale.Identity()
	staleAdvice.Request = stale.ID
	if _, err := root.AllocateTokens(context.Background(), q, r, a, allocationTestGuard); err != nil {
		t.Fatal(err)
	}
	if _, err := root.AllocateTokens(context.Background(), q, stale, staleAdvice, allocationTestGuard); !errors.Is(err, budgetplan.ErrStale) {
		t.Fatal(err)
	}
	q.ClaimToken = "old-owner"
	if _, err := root.AllocateTokens(context.Background(), q, r, a, allocationTestGuard); !errors.Is(err, ErrStaleRun) {
		t.Fatal(err)
	}
	if _, err := root.store.db.Exec(`UPDATE flow_token_allocations SET position=2`); err == nil {
		t.Fatal("mutable ledger")
	}
}

func allocationTestGuard(commit func() error) error { return commit() }
