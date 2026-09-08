package flow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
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
	if receipts[0].Expansion.NextRevision+receipts[1].Expansion.NextRevision != 5 {
		t.Fatal("not serialized into distinct revisions")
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
	if _, err := r.store.db.Exec("CREATE TRIGGER fail_sibling BEFORE INSERT ON flow_graphs WHEN NEW.revision=3 BEGIN SELECT RAISE(ABORT,'before rebased commit'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, results[1], a); err == nil {
		t.Fatal("missing rollback")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("partial rebased settlement")
	}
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
	for _, kind := range []string{"executor", "policy", "input edge", "fixed input", "fixed policy", "retired", "intermediate authority"} {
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
				if _, err := r.store.db.Exec("UPDATE flow_runs SET "+column+"='{}' WHERE id=?", results[1].RunID); err != nil {
					t.Fatal(err)
				}
			} else {
				b, err := r.QueryBundle(ctx, results[1].Project, "goal-id", 0)
				if err != nil {
					t.Fatal(err)
				}
				mutateSiblingBinding(&b, kind)
				installLineageTestRevision(t, r, &b)
				if kind == "intermediate authority" {
					// Restore the latest binding but leave the changed intermediate revision.
					mutateSiblingBinding(&b, "restore executor")
					installLineageTestRevision(t, r, &b)
				}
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

// Install a hostile immutable revision directly: public Publish remains locked.
func installLineageTestRevision(t *testing.T, r Root, b *GoalBundle) {
	t.Helper()
	previous := b.Graph.Revision
	b.Graph.Revision++
	*b = canonicalBundle(*b)
	if _, err := r.store.db.Exec("INSERT INTO flow_graphs SELECT project,id,?,kind,goal_id,task_id,schema_version,?,? FROM flow_graphs WHERE kind='task' AND revision=?", b.Graph.Revision, b.Graph.ContentDigest[:], canonicalJSON(*b), previous); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec("UPDATE flow_goals SET graph_revision=?", b.Graph.Revision); err != nil {
		t.Fatal(err)
	}
}

func mutateSiblingBinding(b *GoalBundle, kind string) {
	g := &b.Tasks[0].Graph
	id := NodeID("sibling-" + string(DevelopmentReview))
	for i := range g.Nodes {
		if g.Nodes[i].ID != id {
			continue
		}
		switch kind {
		case "executor", "intermediate authority":
			g.Nodes[i].ExecutorKey = "unauthorized"
		case "restore executor":
			g.Nodes[i].ExecutorKey = "opaque"
		case "policy":
			g.Nodes[i].Policy.Revision++
		}
	}
	if kind == "input edge" {
		for i := range g.Edges {
			if g.Edges[i].To == id {
				g.Edges[i].Output = "different"
				break
			}
		}
	}
	if kind == "retired" {
		for i := range g.Development.Nodes {
			if g.Development.Nodes[i].ID == id {
				g.Development.Nodes[i].Retired = true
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
	if _, err := r.Settle(ctx, parked); err != nil {
		t.Fatal(err)
	}
	results[0].Outcome = "pass"
	setReviewFixtureVerdict(&results[0])
	if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: parked.Project, CommandID: "resume-sibling", ExpectedRun: parked.RunID, BudgetReference: "new-budget"}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: parked.Project, Goal: "goal-id", CommandID: "resumed-sibling"})
	if err != nil || claim.Request == nil {
		t.Fatalf("resume: %+v %v", claim, err)
	}
	assertContinuationBinding(t, *claim.Request, "checkpoint", "remaining", "new-budget")
	if claim.Request.ExecutionGraph.Revision != 2 || claim.Request.RunID == parked.RunID {
		t.Fatal("terminal Run reopened")
	}
}

func TestDevelopmentExpansionAcceptsOtherTaskInFlight(t *testing.T) {
	b := developmentSettlementBundle()
	other := validBundle().Tasks[0]
	other.ID, other.Key, other.Graph.Revision.ID = "other-task", "z-other", "other-graph"
	other.Graph.Nodes = other.Graph.Nodes[:1]
	other.Graph.Nodes[0].ID, other.Graph.Nodes[0].Key = "other-node", "other-node"
	other.Graph.Edges = nil
	other.Graph.CompletionNodes = []NodeID{"other-node"}
	b.Tasks = append(b.Tasks, other)
	r, result := startDevelopmentSettlement(t, b)
	r.store.runtime.policy.Capacity = 2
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
	if err := reopened.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	var state, slot string
	if err := reopened.store.db.QueryRow("SELECT state FROM flow_nodes WHERE graph_revision=2 AND id=?", NodeID("sibling-"+string(DevelopmentReview))).Scan(&state); err != nil || state != "parked" {
		t.Fatalf("projection %s %v", state, err)
	}
	if err := reopened.store.db.QueryRow("SELECT state FROM flow_slots WHERE run_id=?", results[1].RunID).Scan(&slot); err != nil || slot != "quarantined" {
		t.Fatalf("effect fence %s %v", slot, err)
	}
	if _, err := reopened.SettleDevelopment(ctx, results[1], DevelopmentExpansionApplication{}); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("revoked result: %v", err)
	}
}
