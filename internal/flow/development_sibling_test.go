package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

// Parallel work uses Implement stages. Prepare/Gate/Review/Publish share the
// target reservation and cannot run concurrently just to construct a fixture.
func siblingDevelopmentFixture(t *testing.T) (Root, []SettleCommand) {
	t.Helper()
	b := siblingImplementationBundle()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	integrationReadyBundle(t, r, b)
	var results []SettleCommand
	for _, id := range []WorkID{WorkID(DevelopmentImplement), WorkID("sibling-" + string(DevelopmentImplement))} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-" + string(id)})
		if err != nil || claim.Request == nil {
			t.Fatalf("%s: %+v %v", id, claim, err)
		}
		assertFixtureAuthoredWork(t, r, *claim.Request, id)
		results = append(results, developmentStageResult(*claim.Request, DevelopmentImplement, DevelopmentSubmitted, "result-"+string(id)))
	}
	return r, results
}

func siblingImplementationBundle() GoalBundle {
	b := integrationBundle("project", "repo/main", 0)
	g := &b.Tasks[0].Workflow
	g.Units[0].Outputs = append(g.Units[0].Outputs, developmentPort("workspace", "workspace_receipt"))
	g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: DevelopmentImplement, ExecutorKey: "opaque", Policy: *g.Units[0].Policy})
	id := WorkID(DevelopmentImplement)
	n := developmentNodeFor(*g, DevelopmentExpansionWork{ID: id, Stage: DevelopmentImplement})
	finalizeID := WorkID(DevelopmentFinalize)
	finalize := developmentNodeFor(*g, DevelopmentExpansionWork{ID: finalizeID, Stage: DevelopmentFinalize})
	g.Units = append(g.Units, n, finalize)
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: id, Stage: DevelopmentImplement, Round: 1, BranchID: "main"})
	g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: finalizeID, Stage: DevelopmentFinalize, Round: 1, BranchID: "main"})
	for i := range g.Units {
		if g.Units[i].ID != "seed" && g.Units[i].ID != id {
			g.Units[i].Key = WorkKey("zz-" + string(g.Units[i].Key))
		}
	}
	for i := range g.Requirements {
		if g.Requirements[i].Input == "implementation" {
			g.Requirements[i].From = finalizeID
		}
	}
	for _, port := range n.Inputs {
		g.Requirements = append(g.Requirements, WorkDependency{From: "seed", To: id, Kind: Consumes, Output: port.Name, Input: port.Name})
	}
	g.Requirements = append(g.Requirements,
		WorkDependency{From: id, To: finalizeID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		WorkDependency{From: id, To: finalizeID, Kind: Consumes, Output: "submission", Input: "submission"},
		WorkDependency{From: finalizeID, To: WorkID(DevelopmentPrepare), Kind: OnOutcome, Outcome: string(DevelopmentFinalized)},
	)
	for _, original := range append([]WorkUnit{}, g.Units[1:]...) {
		original.ID, original.Key = WorkID("sibling-"+string(original.ID)), WorkKey("sibling-"+string(original.Key))
		g.Units = append(g.Units, original)
	}
	for _, original := range append([]DevelopmentWorkBinding{}, g.Development.Units...) {
		original.ID = WorkID("sibling-" + string(original.ID))
		original.BranchID = "sibling"
		g.Development.Units = append(g.Development.Units, original)
	}
	for _, e := range append([]WorkDependency{}, g.Requirements...) {
		e.To = WorkID("sibling-" + string(e.To))
		if e.From != "seed" {
			e.From = WorkID("sibling-" + string(e.From))
		}
		g.Requirements = append(g.Requirements, e)
	}
	g.Required = append(g.Required, WorkID("sibling-"+string(DevelopmentPublish)))
	return b
}

func TestDevelopmentSiblingStalePlanRebasesWithoutNewRun(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	apps := []DevelopmentExpansionApplication{developmentApplication(t, r, results[0]), developmentApplication(t, r, results[1])}
	first, err := r.SettleDevelopment(ctx, results[0], apps[0])
	if err != nil {
		t.Fatal(err)
	}
	assertSiblingActiveProjection(t, r, results[1])
	second, err := r.SettleDevelopment(ctx, results[1], apps[1])
	if err != nil {
		t.Fatal(err)
	}
	if second.Expansion.Identity != apps[1].Plan.Identity || second.Expansion.WorkflowRun != apps[1].Plan.WorkflowRun {
		t.Fatalf("rebase: %+v", second.Expansion)
	}
	b, err := r.QueryBundle(ctx, results[0].Project, "goal-id", 0)
	if err != nil || b.Graph.Revision != 1 || len(b.Tasks[0].Workflow.Required) != 2 {
		t.Fatalf("bundle: %+v %v", b, err)
	}
	assertSiblingHistoryAndReplay(t, r, results, apps, []SettleReceipt{first, second})
}

func assertSiblingActiveProjection(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	var snapshot DecisionSnapshot
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		var err error
		snapshot, _, err = loadClaimSnapshot(context.Background(), tx, ClaimCommand{Project: c.Project, Goal: "goal-id"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var work WorkID
	if err := r.store.db.QueryRow("SELECT work_unit FROM flow_executions WHERE project=? AND id=?", c.Project, c.RunID).Scan(&work); err != nil {
		t.Fatal(err)
	}
	n := snapshot.Units[work]
	if n.ActiveRun != c.RunID || !n.HasHistory || n.State != WorkRunning {
		t.Fatalf("lost in-flight projection: %+v", n)
	}
}

func assertSiblingHistoryAndReplay(t *testing.T, r Root, results []SettleCommand, apps []DevelopmentExpansionApplication, receipts []SettleReceipt) {
	t.Helper()
	for i, c := range results {
		var count int
		var workflow string
		var state string
		if err := r.store.db.QueryRow("SELECT workflow_id,state FROM flow_execution_records WHERE id=?", c.RunID).Scan(&workflow, &state); err != nil || workflow != apps[i].Plan.WorkflowRun || state != "succeeded" {
			t.Fatalf("fixed history: %s %s %v", workflow, state, err)
		}
		if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_records WHERE work_unit=(SELECT work_unit FROM flow_execution_records WHERE id=?)", c.RunID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("rerun: %d %v", count, err)
		}
		replay, err := r.SettleDevelopment(context.Background(), c, apps[i])
		if err != nil || !reflect.DeepEqual(receipts[i], replay) {
			t.Fatalf("replay: %+v %v", replay, err)
		}
	}
}
