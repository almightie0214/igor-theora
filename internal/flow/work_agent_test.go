package flow

import (
	"context"
	"testing"
)

func TestWorkAgentPersistsAcrossReopenAndClaimTransfer(t *testing.T) {
	ctx := context.Background()
	r, q, db, policy := callWaitFixture(t)
	want := WorkAgent{Agent: "original", Role: "implementer"}
	got, err := r.AssignWorkAgent(ctx, q, want)
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	r, err = Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, err = r.AssignWorkAgent(ctx, q, want); err == nil {
		t.Fatal("stale claim assigned work")
	}
	next, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: q.Project, CommandID: "transfer"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	got, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "new-config-choice", Role: "implementer"})
	if err != nil || got != want {
		t.Fatal("employee changed", got, err)
	}
	if _, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "original", Role: "reviewer"}); err == nil {
		t.Fatal("work Role changed")
	}
}

func TestWorkAgentSeparatesImplementationAndReview(t *testing.T) {
	ctx := context.Background()
	r, q, _, _ := callWaitFixture(t)
	if _, err := r.AssignWorkAgent(ctx, q, WorkAgent{Agent: "employee", Role: "implementer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(ctx, successResult(q)); err != nil {
		t.Fatal(err)
	}
	next, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: q.Project, CommandID: "review"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	if _, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "employee", Role: "reviewer"}); err == nil {
		t.Fatal("author reviewed own work")
	}
	if _, err = r.AssignWorkAgent(ctx, *next.Request, WorkAgent{Agent: "independent", Role: "reviewer"}); err != nil {
		t.Fatal(err)
	}
}
