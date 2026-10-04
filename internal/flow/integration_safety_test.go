package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestIntegrationReservationSurvivesPrepareSettlement(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReady(t, r, "first", "repo/main", 0)
	first, err := r.Claim(ctx, ClaimCommand{Project: "first", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || first.Request == nil {
		t.Fatalf("prepare: %+v %v", first, err)
	}
	q := *first.Request
	c := developmentStageResult(q, DevelopmentPrepare, DevelopmentClean, "prepared")
	c.Project, c.RunID = q.Project, q.RunID
	c.CommandID, c.ResultID = "prepared", "prepared"
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if _, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	integrationReady(t, r, "second", "repo/main", 99)
	blocked, err := r.Claim(ctx, ClaimCommand{Project: "second", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || blocked.Request != nil {
		t.Fatalf("reservation lost at settlement: %+v %v", blocked, err)
	}
	gate, err := r.Claim(ctx, ClaimCommand{Project: "first", Goal: "goal-id", CommandID: "gate"})
	if err != nil || gate.Request == nil {
		t.Fatalf("gate: %+v %v", gate, err)
	}
	assertFixtureAuthoredWork(t, r, *gate.Request, WorkID(DevelopmentGate))
	if !reflect.DeepEqual(gate.Request.Integration, q.Integration) {
		t.Fatalf("round binding: %+v", gate.Request)
	}
}

func TestIntegrationClaimRollbackAndReplay(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	integrationReady(t, r, "first", "repo/main", 0)
	// Receipt write is after the reservation, Run, slot and resource writes.
	_, err := r.store.db.Exec(`CREATE TRIGGER fail_claim BEFORE INSERT ON flow_receipts WHEN NEW.command_id='prepare' BEGIN SELECT RAISE(ABORT,'injected'); END`)
	if err != nil {
		t.Fatal(err)
	}
	command := ClaimCommand{Project: "first", Goal: "goal-id", CommandID: "prepare"}
	if _, err := r.Claim(ctx, command); err == nil {
		t.Fatal("expected rollback")
	}
	entries, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) != 1 || entries[0].Reserved {
		t.Fatalf("leaked reservation: %+v %v", entries, err)
	}
	if _, err := r.store.db.Exec("DROP TRIGGER fail_claim"); err != nil {
		t.Fatal(err)
	}
	receipt, err := r.Claim(ctx, command)
	if err != nil || receipt.Request == nil {
		t.Fatalf("claim: %+v %v", receipt, err)
	}
	replay, err := r.Claim(ctx, command)
	if err != nil || !replay.Replayed || !reflect.DeepEqual(receipt.Request, replay.Request) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
}

func TestIntegrationReadinessRollback(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	sentinel := errors.New("rollback")
	b := integrationBundle("p", "repo/main", 0)
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	// Exercise the queue/event write inside the same rollback boundary as settlement.
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		n := b.Tasks[0].Workflow.Development.Units[0]
		if err := insertIntegrationReady(ctx, tx, b, b.Tasks[0], n); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	entries, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) != 0 {
		t.Fatalf("readiness escaped transaction: %+v %v", entries, err)
	}
}

func TestIntegrationDependencyAndCapacityReadiness(t *testing.T) {
	ctx := context.Background()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo/main", 0)
	prerequisite := validBundle().Tasks[0]
	prerequisite.ID, prerequisite.Key = "prerequisite", "prerequisite"
	prerequisite.Workflow.WorkflowRun = "prerequisite-graph"
	b.Edges = []TaskEdge{{From: prerequisite.ID, To: b.Tasks[0].ID, Kind: RequiresSuccess}}
	b.Tasks = append(b.Tasks, prerequisite)
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	entries, err := r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) != 0 {
		t.Fatalf("unready task queued: %+v %v", entries, err)
	}
	// Readiness settlement must ignore occupied model capacity in other Projects.
	integrationReady(t, r, "busy", "repo/other", 0)
	busy, err := r.Claim(ctx, ClaimCommand{Project: "busy", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || busy.Request == nil {
		t.Fatalf("busy: %+v %v", busy, err)
	}
	integrationReady(t, r, "ready", "repo/main", 0)
	entries, err = r.QueryIntegrationQueue(ctx, "repo/main")
	if err != nil || len(entries) != 1 || entries[0].Project != "ready" {
		t.Fatalf("readiness: %+v %v", entries, err)
	}
}

func TestIntegrationGitTargetKeyPinnedToRegisteredWork(t *testing.T) {
	before := registeredSpecification(canonicalBundle(integrationBundle("p", "repo/main", 0)).Tasks[0].Workflow, "workflow")
	after := canonicalBundle(GoalBundle{Tasks: []Task{{Workflow: before}}}).Tasks[0].Workflow
	after.Development.IntegrationGitTargetKey = "repo/other"
	after = registeredSpecification(after, "workflow")
	for i, unit := range before.Units {
		if !reflect.DeepEqual(unit, after.Units[i]) || unit.Work.IntegrationGitTargetKey != "repo/main" {
			t.Fatal("template mutation replaced immutable source target", unit, after.Units[i])
		}
	}
}

func TestIntegrationStageOwnershipFailsClosed(t *testing.T) {
	b := integrationBundle("p", "repo/main", 0)
	task := b.Tasks[0]
	entry := IntegrationEntry{Project: "p", Task: task.ID, WorkflowRun: task.Workflow.WorkflowRun, BranchID: "main", Round: 1, Prepare: WorkID(DevelopmentPrepare), Reserved: true}
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview, DevelopmentPublish} {
		n := DevelopmentWorkBinding{ID: WorkID(stage), Stage: stage, BranchID: "main", Round: 1}
		if !integrationOwnsStage(entry, "p", task, n) {
			t.Fatalf("owner rejected: %s", stage)
		}
		n.Round++
		if integrationOwnsStage(entry, "p", task, n) {
			t.Fatal("stale round accepted")
		}
	}
	entry.Reserved = false
	if integrationOwnsStage(entry, "p", task, DevelopmentWorkBinding{Stage: DevelopmentReview, BranchID: "main", Round: 1}) {
		t.Fatal("unreserved review accepted")
	}

	entry.Reserved = true
	siblingPrepare := DevelopmentWorkBinding{ID: "sibling-prepare", Stage: DevelopmentPrepare, BranchID: "main", Round: 1}
	siblingGate := DevelopmentWorkBinding{ID: "sibling-gate", Stage: DevelopmentGate, BranchID: "main", Round: 1}
	task.Workflow.Development.Units = append(task.Workflow.Development.Units, siblingPrepare, siblingGate)
	task.Workflow.Requirements = append(task.Workflow.Requirements,
		WorkDependency{From: siblingPrepare.ID, To: siblingGate.ID, Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		WorkDependency{From: siblingPrepare.ID, To: siblingGate.ID, Kind: Consumes, Input: "preparation", Output: "preparation"},
	)
	if integrationOwnsStage(entry, "p", task, siblingGate) {
		t.Fatal("same-round sibling attempt accepted")
	}
}
