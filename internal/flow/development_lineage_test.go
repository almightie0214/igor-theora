package flow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestDevelopmentSiblingConcurrentExpansion(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	apps := []DevelopmentExpansionApplication{developmentApplication(t, r, results[0]), developmentApplication(t, r, results[1])}
	receipts := make([]SettleReceipt, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			receipts[i], errs[i] = r.SettleDevelopment(context.Background(), results[i], apps[i])
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
		if receipts[i].Expansion.Identity != apps[i].Plan.Identity {
			t.Fatal("source identity changed")
		}
	}
	if receipts[0].Expansion.WorkflowRun != apps[0].Plan.WorkflowRun || receipts[1].Expansion.WorkflowRun != apps[1].Plan.WorkflowRun || receipts[0].Expansion.Identity == receipts[1].Expansion.Identity {
		t.Fatal("source-owned work identity changed")
	}
}

func TestDevelopmentSiblingRebaseRollbackAndReopenReplay(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	a := developmentApplication(t, r, results[1])
	if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.store.db.Exec("CREATE TRIGGER fail_sibling BEFORE INSERT ON flow_receipts WHEN NEW.command_id='result-sibling-implement' BEGIN SELECT RAISE(ABORT,'before sibling acceptance'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, results[1], a); err == nil {
		t.Fatal("missing rollback")
	}
	assertDevelopmentObservationDelta(t, r, results[1], before)
	if _, err := r.store.db.Exec("DROP TRIGGER fail_sibling"); err != nil {
		t.Fatal(err)
	}
	first, err := r.SettleDevelopment(ctx, results[1], a)
	if err != nil {
		t.Fatal(err)
	}
	reopened := reopenDevelopmentDatabase(t, r)
	again, err := reopened.SettleDevelopment(ctx, results[1], a)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("reopen replay: %+v %v", again, err)
	}
}

func TestDevelopmentSiblingBindingChangesRejectWithoutSettlement(t *testing.T) {
	for _, kind := range []string{"executor", "policy", "input edge", "fixed input", "fixed policy", "retired"} {
		t.Run(kind, func(t *testing.T) {
			r, results := siblingDevelopmentFixture(t)
			ctx := context.Background()
			a := developmentApplication(t, r, results[1])
			if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
				t.Fatal(err)
			}
			if kind == "fixed input" || kind == "fixed policy" {
				column := "fixed_inputs"
				if kind == "fixed policy" {
					column = "fixed_policy"
				}
				if _, err := r.store.db.Exec("DROP TRIGGER flow_executions_no_update"); err != nil {
					t.Fatal(err)
				}
				if _, err := r.store.db.Exec("UPDATE flow_executions SET "+column+"='{}' WHERE id=?", results[1].RunID); err != nil {
					t.Fatal(err)
				}
			} else {
				b, err := r.QueryBundle(ctx, results[1].Project, "goal-id", 0)
				if err != nil {
					t.Fatal(err)
				}
				mutateSiblingBinding(&b, kind)
				corruptRegisteredSiblingFixture(t, r, &b)

			}
			before := developmentCounts(t, r)
			if _, err := r.SettleDevelopment(ctx, results[1], a); !errors.Is(err, ErrStaleRun) {
				t.Fatalf("binding accepted: %v", err)
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("invalid binding released effects or wrote results")
			}
		})
	}
}

// Bypass the immutable registration fence solely to verify corruption rejection.
func corruptRegisteredSiblingFixture(t *testing.T, r Root, b *GoalBundle) {
	t.Helper()
	g := b.Tasks[0].Workflow
	id := WorkID("sibling-" + string(DevelopmentImplement))
	for _, u := range g.Units {
		if u.AuthoredWork == id {
			id = u.ID
			break
		}
	}
	if _, err := r.store.db.Exec("DROP TRIGGER flow_work_units_no_update"); err != nil {
		t.Fatal(err)
	}
	for _, u := range g.Units {
		if u.ID != id {
			continue
		}
		var requirements []WorkDependency
		for _, d := range g.Requirements {
			if d.To == id {
				requirements = append(requirements, d)
			}
		}
		result, err := r.store.db.Exec("UPDATE flow_work_units SET definition=?,requirements=? WHERE project=? AND workflow_id=? AND id=?", canonicalJSON(u), canonicalJSON(requirements), b.Project, g.WorkflowRun, id)
		if err != nil {
			t.Fatal(err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			t.Fatal("corruption fixture did not target the registered source", count, err)
		}
	}
	for _, binding := range g.Development.Units {
		if binding.ID == id && binding.Retired {
			if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='skipped' WHERE project=? AND workflow_id=? AND id=?", b.Project, g.WorkflowRun, id); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDevelopmentSiblingRegisteredAuthorityIsImmutable(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	before := developmentCounts(t, r)
	for _, statement := range []string{
		"UPDATE flow_work_units SET definition='{}'",
		"UPDATE flow_work_units SET requirements='[]'",
		"DELETE FROM flow_work_units",
	} {
		if _, err := r.store.db.Exec(statement); err == nil {
			t.Fatal("registered authority was mutable", statement)
		}
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("rejected authority mutation changed persistence")
	}
	for _, result := range results {
		if _, err := r.SettleDevelopment(t.Context(), result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(err)
		}
	}
}

func mutateSiblingBinding(b *GoalBundle, kind string) {
	g := &b.Tasks[0].Workflow
	id := WorkID("sibling-" + string(DevelopmentImplement))
	for _, u := range g.Units {
		if u.AuthoredWork == id {
			id = u.ID
			break
		}
	}
	for i := range g.Units {
		if g.Units[i].ID != id {
			continue
		}
		switch kind {
		case "executor":
			g.Units[i].ExecutorKey = "unauthorized"
		case "policy":
			g.Units[i].Policy.Revision++
		}
	}
	if kind == "input edge" {
		for i := range g.Requirements {
			if g.Requirements[i].To == id {
				g.Requirements[i].Output = "different"
				break
			}
		}
	}
	if kind == "retired" {
		for i := range g.Development.Units {
			if g.Development.Units[i].ID == id {
				g.Development.Units[i].Retired = true
			}
		}
	}
}

func TestDevelopmentSiblingResumeKeepsContinuation(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	parked := results[1]
	parked.Class, parked.Outcome, parked.Outputs = "budget_exhausted", "", nil
	parked.ReplayClass = ReplaySideEffectFree
	parked.Checkpoint, parked.RemainingWork, parked.BudgetEvidence = []byte("checkpoint"), "remaining", "old-budget"
	joinExecutionFixture(t, r, parked.Project, parked.RunID)
	if _, err := r.Settle(ctx, parked); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: parked.Project, CommandID: "resume-sibling", ExpectedRun: parked.RunID, BudgetReference: "new-budget"}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: parked.Project, Goal: "goal-id", CommandID: "resumed-sibling"})
	if err == nil && claim.Request != nil && claim.Request.ContinuationRun != parked.RunID {
		assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentFinalize))
		claim, err = r.Claim(ctx, ClaimCommand{Project: parked.Project, Goal: "goal-id", CommandID: "resumed-sibling-after-finalizer"})
	}
	if err != nil || claim.Request == nil {
		t.Fatalf("resume: %+v %v", claim, err)
	}
	assertContinuationBinding(t, *claim.Request, "checkpoint", "remaining", "new-budget")
	if claim.Request.WorkflowRun == "" || claim.Request.RunID == parked.RunID {
		t.Fatal("terminal Run reopened")
	}
}

func TestDevelopmentExpansionAcceptsOtherTaskInFlight(t *testing.T) {
	b := developmentSettlementBundle()
	other := validBundle().Tasks[0]
	other.ID, other.Key, other.Workflow.WorkflowRun = "other-task", "z-other", "other-graph"
	other.Workflow.Units = other.Workflow.Units[:1]
	other.Workflow.Units[0].ID, other.Workflow.Units[0].Key = "other-node", "other-node"
	other.Workflow.Requirements = nil
	other.Workflow.Required = []WorkID{"other-node"}
	b.Tasks = append(b.Tasks, other)
	r, result := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "other-claim"})
	if err != nil || claim.Request == nil || claim.Request.Task != other.ID {
		t.Fatalf("other Task: %+v %v", claim, err)
	}
	if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadClaimMaterial(ctx, *claim.Request); err != nil {
		t.Fatal(err)
	}
	otherResult := successResult(*claim.Request)
	otherResult.CommandID, otherResult.ResultID = "other-result", "other-result"
	if _, err := r.Settle(ctx, otherResult); err != nil {
		t.Fatal(err)
	}
}

func TestDevelopmentSiblingRecoveryUsesCurrentProjection(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
		t.Fatal(err)
	}
	reopened := reopenDevelopmentDatabase(t, r)
	if err := reopened.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := reopened.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE id=(SELECT work_unit FROM flow_executions WHERE project=? AND id=?) AND workflow_id=(SELECT workflow_id FROM flow_executions WHERE project=? AND id=?)", results[1].Project, results[1].RunID, results[1].Project, results[1].RunID).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("projection %s %v", state, err)
	}
	if runtimeExecutionLive(&reopened.store.runtime, ExecutionClaim{Project: results[1].Project, RunID: results[1].RunID}) {
		t.Fatal("reopen restored physical ownership")
	}
	if _, err := reopened.SettleDevelopment(ctx, results[1], DevelopmentExpansionApplication{}); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("revoked result: %v", err)
	}
}
