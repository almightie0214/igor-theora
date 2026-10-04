package flow

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationUnreservedParkDoesNotBlockOtherProject(t *testing.T) {
	ctx := context.Background()
	r, b, finalizer := unreservedFinalizerPark(t)
	var state string
	err := r.store.db.QueryRow(`SELECT n.state FROM flow_work_progress n JOIN flow_tasks t ON t.project=n.project AND t.workflow_id=n.workflow_id WHERE n.project=? AND n.id=?`, b.Project, finalizer).Scan(&state)
	if err != nil || state != "parked" {
		t.Fatalf("current finalizer: %s %v", state, err)
	}
	integrationReady(t, r, "second", "repo/main", 0)
	next, err := r.Claim(ctx, ClaimCommand{Project: "second", Goal: b.ID, CommandID: "prepare"})
	if err != nil || next.Request == nil {
		t.Fatalf("parked waiter blocks target: %+v %v", next, err)
	}
}

func unreservedFinalizerPark(t *testing.T) (Root, GoalBundle, WorkID) {
	ctx := context.Background()
	r := integrationRoot(t)
	b := integrationBundle("first", "repo/main", 0)
	g := &b.Tasks[0].Workflow
	g.Units[0].Outputs = append(g.Units[0].Outputs, developmentPort("workspace", "workspace_receipt"))
	g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: DevelopmentImplement, ExecutorKey: "implementer", Policy: *g.Units[0].Policy})
	fix := DevelopmentExpansionWork{ID: "a-implement", Stage: DevelopmentImplement, Round: 1, BranchID: "main"}
	finalizer := DevelopmentExpansionWork{ID: "a-finalize", Stage: DevelopmentFinalize, Round: 1, BranchID: "main"}
	g.Units = append(g.Units, developmentNodeFor(*g, fix), developmentNodeFor(*g, finalizer))
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: fix.ID, Stage: fix.Stage, Round: fix.Round, BranchID: fix.BranchID})
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: finalizer.ID, Stage: finalizer.Stage, Round: finalizer.Round, BranchID: finalizer.BranchID})
	g.Requirements = append(g.Requirements,
		WorkDependency{From: "seed", To: fix.ID, Kind: Consumes, Input: "specification", Output: "specification"},
		WorkDependency{From: "seed", To: fix.ID, Kind: Consumes, Input: "workspace", Output: "workspace"},
		WorkDependency{From: fix.ID, To: finalizer.ID, Kind: Consumes, Input: "submission", Output: "submission"},
		WorkDependency{From: fix.ID, To: finalizer.ID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		WorkDependency{From: finalizer.ID, To: WorkID(DevelopmentPrepare), Kind: RequiresSuccess},
	)
	integrationReadyBundle(t, r, b)
	entries, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) > 0 && entries[0].Reserved {
		t.Fatalf("queue: %+v %v", entries, err)
	}
	q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fix"})
	if err != nil || q.Request == nil {
		t.Fatalf("fix: %+v %v", q, err)
	}
	assertFixtureAuthoredWork(t, r, *q.Request, fix.ID)
	c := developmentStageResult(*q.Request, DevelopmentImplement, DevelopmentSubmitted, "implemented")
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	finalizerClaim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "finalize"})
	if err != nil || finalizerClaim.Request == nil {
		t.Fatal(finalizerClaim, err)
	}
	assertFixtureAuthoredWork(t, r, *finalizerClaim.Request, "a-finalize")
	park := successResult(*finalizerClaim.Request)
	park.CommandID, park.ResultID, park.Class, park.Outcome, park.Outputs = "park-finalizer", "park-finalizer", "budget_exhausted", "", nil
	park.BudgetEvidence = "spent"
	if _, err = r.Settle(ctx, park); err != nil {
		t.Fatal(err)
	}
	return r, b, finalizerClaim.Request.WorkUnit
}

func TestIntegrationReservedParkStillBlocksOtherProject(t *testing.T) {
	for _, effect := range []string{"settled", "unknown"} {
		t.Run(effect, func(t *testing.T) {
			ctx := context.Background()
			r := integrationRoot(t)
			integrationReady(t, r, "first", "repo/main", 0)
			q, err := r.Claim(ctx, ClaimCommand{Project: "first", Goal: "goal-id", CommandID: "prepare"})
			if err != nil || q.Request == nil {
				t.Fatalf("Prepare: %+v %v", q, err)
			}
			c := successResult(*q.Request)
			c.CommandID, c.ResultID = "prepare-park", "prepare-park"
			c.Class, c.EffectState, c.Outputs = "budget_exhausted", effect, nil
			if _, err := r.Settle(ctx, c); err != nil {
				t.Fatal(err)
			}
			integrationReady(t, r, "second", "repo/main", 0)
			next, err := r.Claim(ctx, ClaimCommand{Project: "second", Goal: "goal-id", CommandID: "prepare"})
			if err != nil || next.Request != nil || next.Reason != "integration_wait" {
				t.Fatalf("reserved owner bypassed: %+v %v", next, err)
			}
		})
	}
}

func TestIntegrationPublishRejectsMissingPrepareTopology(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	b := developmentSettlementBundle()
	for i := range b.Tasks[0].Workflow.Development.Units {
		if b.Tasks[0].Workflow.Development.Units[i].Stage == DevelopmentPrepare {
			b.Tasks[0].Workflow.Development.Units[i].Retired = true
		}
	}
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "invalid", Bundle: b}); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatalf("target-enabled Review without Prepare accepted: %v", err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_graphs").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid graph persisted: %d %v", count, err)
	}
}

func TestDevelopmentRequiresTargetButGenericGraphsRemainValid(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Workflow.Development.IntegrationGitTargetKey = ""
	if err := ValidateBundle(b.Project, b); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatal("targetless development admitted", err)
	}
	generic := validBundle()
	if err := ValidateBundle(generic.Project, generic); err != nil {
		t.Fatal("generic graph rejected", err)
	}
}
