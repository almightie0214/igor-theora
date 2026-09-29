package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestIntegrationHeadChangeAtRoundLimitStartsFreshAttempt(t *testing.T) {
	r, c, i := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil || p.TaskState != TaskActive || len(p.AddUnits) != 4 {
		t.Fatal(p, err)
	}
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p}); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{}); err != nil {
		t.Fatal(err)
	}
	queue, err := r.QueryIntegrationQueue(ctx, i.Candidate.IntegrationGitTargetKey)
	if err != nil || len(queue) != 2 || queue[1].Round != 1 {
		t.Fatal(queue, err)
	}
}

func TestIntegrationHeadChangeReceiptFailureRollsBackAllWrites(t *testing.T) {
	r, c, i := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.store.db.Exec("CREATE TRIGGER fail_head_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='head-change' BEGIN SELECT RAISE(ABORT,'injected'); END")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p}); err == nil {
		t.Fatal("injection did not fail")
	}
	b, err := r.QueryBundle(ctx, c.Project, i.Request.Goal, 0)
	if err != nil || lineageTask(b, i.Request.Task).Workflow.WorkflowRun != p.WorkflowRun {
		t.Fatal(b.Graph, err)
	}
	intent, err := r.QueryIntegrationIntent(ctx, c.Project, i.Identity)
	if err != nil || intent.State != "unknown" {
		t.Fatal(intent, err)
	}
	queue, err := r.QueryIntegrationQueue(ctx, i.Candidate.IntegrationGitTargetKey)
	if err != nil || len(queue) != 1 || !queue[0].Reserved {
		t.Fatal(queue, err)
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE project=? AND id=?", c.Project, c.RunID).Scan(&state); err != nil || state != "observed" {
		t.Fatal(state, err)
	}
	if _, err = r.store.db.Exec("DROP TRIGGER fail_head_receipt"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p}); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationHeadChangeRejectsOldRoundArtifactBindings(t *testing.T) {
	r, c, _ := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	a := DevelopmentExpansionApplication{Plan: p, Bindings: []WorkDependency{{From: WorkID(DevelopmentPrepare), To: p.AddUnits[2].ID, Kind: Consumes, Input: "preparation", Output: "preparation"}}}
	if _, err := r.SettleDevelopment(ctx, c, a); err == nil {
		t.Fatal("old round binding accepted")
	}
	if _, err := r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p}); err != nil {
		t.Fatal("valid source-owned retry after rejected binding failed", err)
	}
}

func TestIntegrationHeadChangeConcurrentDuplicateCreatesOneRound(t *testing.T) {
	r, c, i := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, command := range []string{"head-change", "head-change-copy"} {
		go func(command string) {
			copy := c
			copy.CommandID = command
			_, err := r.SettleDevelopment(ctx, copy, DevelopmentExpansionApplication{Plan: p})
			results <- err
		}(command)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	queue, err := r.QueryIntegrationQueue(ctx, i.Candidate.IntegrationGitTargetKey)
	if err != nil || len(queue) != 2 {
		t.Fatal(queue, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestIntegrationHeadChangeSameTreeRequiresNewHeadReview(t *testing.T) {
	r, c, i := headChangeFixture(t)
	ctx := context.Background()
	p, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, DevelopmentExpansionApplication{Plan: p}); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	binding := i.Candidate.Binding
	binding.Head = strings.Repeat("e", 40)
	binding.Candidate.Object = "new-preparation"
	binding.Candidate.Digest = sha256.Sum256([]byte("new preparation same tree"))
	for index, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: i.Request.Goal, CommandID: "new-" + string(stage)})
		if err != nil || claim.Request == nil || claim.Request.WorkUnit != p.AddUnits[index].ID {
			t.Fatal(claim, err)
		}
		outcomes := []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}
		result := developmentStageResult(*claim.Request, stage, outcomes[index], "new-result-"+string(stage))
		setNewHeadReviewPayload(t, r, &result, stage, binding)
		if _, err = r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
			t.Fatal(stage, err)
		}
	}
	var state string
	if err = r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='downstream'", c.Project).Scan(&state); err != nil || state != "pending" {
		t.Fatal(state, err)
	}
}

func setNewHeadReviewPayload(t *testing.T, r Root, c *SettleCommand, stage DevelopmentStage, binding ReviewBinding) {
	t.Helper()
	c.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
	switch stage {
	case DevelopmentPrepare:
		c.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
	case DevelopmentGate:
		c.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
	case DevelopmentReview:
		// An old pass over the identical tree cannot satisfy the new H/receipt.
		if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
			q, _, err := r.store.settlementRun(t.Context(), tx, *c)
			if err != nil {
				return err
			}
			snapshot, _, err := loadClaimSnapshot(t.Context(), tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
			if err != nil {
				return err
			}
			return validateDevelopmentReview(t.Context(), tx, snapshot.Bundle, q, *c)
		}); err == nil {
			t.Fatal("old same-tree verdict accepted")
		}
		var verdict ReviewVerdict
		if err := decodeReviewJSON(c.Outputs[0].Payload, &verdict); err != nil {
			t.Fatal(err)
		}
		verdict.Binding = binding
		c.Outputs[0].Payload = canonicalJSON(verdict)
		c.ReviewIntegration.Binding = binding
	}
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
}
