package flow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestDevelopmentSettlementConcurrentReplayAndClaim(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	a := developmentApplication(t, r, c)
	var wg sync.WaitGroup
	receipts := make([]SettleReceipt, 2)
	errs := make([]error, 3)
	var claim ClaimReceipt
	wg.Add(3)
	for i := range receipts {
		go func(i int) { defer wg.Done(); receipts[i], errs[i] = r.SettleDevelopment(context.Background(), c, a) }(i)
	}
	go func() {
		defer wg.Done()
		claim, errs[2] = r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "race-claim"})
	}()
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(receipts[0], receipts[1]) {
		t.Fatal("replay differs")
	}
	if claim.Request != nil && claim.Request.WorkUnit != a.Plan.AddUnits[0].ID {
		t.Fatalf("partial frontier: %+v", claim)
	}
	var registrations, events int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_work_units WHERE workflow_id=? AND id=?", a.Plan.WorkflowRun, a.Plan.AddUnits[0].ID).Scan(&registrations); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_events WHERE command_id=?", c.CommandID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if registrations != 1 || events != 1 {
		t.Fatalf("duplicate expansion: %d/%d", registrations, events)
	}
}

func TestDevelopmentSettlementUnsafeReplacementRollback(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	a := developmentApplication(t, r, c)
	// Simulate a changed replacement observation after planning. State fencing is
	// checked inside the same transaction, even though the definition is unchanged.
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='running' WHERE id=?", DevelopmentPublish); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.SettleDevelopment(context.Background(), c, a); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatalf("stale observation: %v", err)
	}
	assertDevelopmentObservationDelta(t, r, c, before)
}

func TestDevelopmentReplacementChecksArtifactConsumers(t *testing.T) {
	g := developmentSettlementBundle().Tasks[0].Workflow
	p := DevelopmentExpansionPlan{Source: WorkID(DevelopmentReview), ReplaceUnits: []WorkID{WorkID(DevelopmentPublish)}}
	g.Requirements = append(g.Requirements, WorkDependency{From: WorkID(DevelopmentPublish), To: "external-consumer", Kind: Consumes, Output: "publication", Input: "publication"})
	if err := validateDevelopmentReplacementBindings(g, p); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatalf("retired producer escaped closure: %v", err)
	}
}

func TestDevelopmentSettlementOperationalFailureKeepsQuarantine(t *testing.T) {
	r, c := developmentSettlementFixture(t)
	before, err := r.QueryBundle(context.Background(), c.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	c.Class, c.EffectState, c.Outcome = "effect_unknown", "unknown", ""
	c.Outputs = nil
	receipt, err := r.Settle(context.Background(), c)
	if err != nil || receipt.Expansion != nil {
		t.Fatalf("failure settlement: %+v %v", receipt, err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_claims WHERE run_id=?", c.RunID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatalf("effect ownership: %s %v", state, err)
	}
	b, err := r.QueryBundle(context.Background(), c.Project, "goal-id", 0)
	if err != nil || b.Graph.Revision != before.Graph.Revision {
		t.Fatalf("failure expanded: %+v %v", b, err)
	}
}

func TestDevelopmentGraphCanonicalOwnershipAndStaticLock(t *testing.T) {
	b := developmentSettlementBundle()
	canonical := canonicalBundle(b)
	digest := canonical.Graph.ContentDigest
	b.Tasks[0].Workflow.Development.Units[0].BranchID = "changed"
	b.Tasks[0].Workflow.Development.Executors[0].ExecutorKey = "changed"
	if canonicalBundle(canonical).Graph.ContentDigest != digest {
		t.Fatal("borrowed template mutated")
	}
	r, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Publish(t.Context(), PublishCommand{Project: canonical.Project, CommandID: "publish-static", Bundle: canonical}); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(t.Context(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, canonical.Project)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: canonical.Project, Goal: canonical.ID, CommandID: "lock-static"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	current, err := r.QueryBundle(context.Background(), canonical.Project, "goal-id", 0)
	if err != nil {
		t.Fatal(err)
	}
	expected := current.Graph.Revision
	current.Graph.Revision++
	current.Tasks[0].Workflow.WorkflowRun += "-replacement"
	if _, err := r.Publish(context.Background(), PublishCommand{Project: canonical.Project, CommandID: "static-replace", ExpectedCurrentRevision: expected, Bundle: current}); !errors.Is(err, ErrRevisionLocked) {
		t.Fatalf("static replacement unlocked: %v", err)
	}
}
