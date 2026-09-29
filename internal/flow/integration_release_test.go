package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func conflictReleaseCommand(t *testing.T, r Root) SettleIntegrationReservationCommand {
	t.Helper()
	ns, err := r.QueryIntegrationConflicts(context.Background(), "p", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	return SettleIntegrationReservationCommand{Project: n.Project, CommandID: "release", Reservation: n.Reservation, ExpectedWorkflowRun: n.WorkflowRun, SourceRun: n.RunID}
}

func TestIntegrationReleaseUnknownScopeAndRollback(t *testing.T) {
	for _, scope := range []ExecutionResources{{}, {EffectKeys: []string{"repo:refs/heads/main"}}, {EffectKeys: []string{"private-checkout"}}} {
		t.Run(fmt.Sprint(scope), func(t *testing.T) {
			r, c := conflictFixture(t, true)
			if len(scope.EffectKeys) > 0 {
				if _, err := r.store.db.Exec("INSERT INTO flow_execution_resources(project,run_id,resources) VALUES(?,?,?) ON CONFLICT(project,run_id) DO UPDATE SET resources=excluded.resources", c.Project, c.RunID, canonicalJSON(scope)); err != nil {
					t.Fatal(err)
				}
			}
			settleConflict(t, r, c)
			command := conflictReleaseCommand(t, r)
			want := len(scope.EffectKeys) > 0 && scope.EffectKeys[0] == "private-checkout"
			var out IntegrationReservationReceipt
			var err error
			if want {
				// A private unknown scope retains its own quarantine while the
				// common conflict transaction releases the unrelated target.
				out = automaticConflictRelease(t, r, command)
			} else {
				assertIntegrationReleaseRollback(t, r, command)
				out, err = r.SettleIntegrationReservation(context.Background(), command)
			}
			if err != nil || out.Released != want || len(out.Quarantined) != 1 || out.TargetQuarantined == want {
				t.Fatal(out, err)
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_claims WHERE run_id=? AND state='quarantined'", c.RunID).Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
			integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
			next, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling", Resources: map[WorkID]ExecutionResources{WorkID(DevelopmentPrepare): {EffectKeys: []string{"private-checkout"}}}})
			if err != nil || next.Request != nil {
				t.Fatal("unknown resource reused", next, err)
			}
			next, err = r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "independent", Resources: map[WorkID]ExecutionResources{WorkID(DevelopmentPrepare): {EffectKeys: []string{"independent"}}}})
			if err != nil || (next.Request != nil) != want {
				t.Fatal(next, err)
			}
		})
	}
}

func automaticConflictRelease(t *testing.T, r Root, command SettleIntegrationReservationCommand) IntegrationReservationReceipt {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_integration_releases WHERE reservation=? AND source_run=?`, command.Reservation, command.SourceRun).Scan(&raw); err != nil {
		t.Fatal("common conflict release was not durable", err)
	}
	var receipt IntegrationReservationReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	return receipt
}

func assertIntegrationReleaseRollback(t *testing.T, r Root, command SettleIntegrationReservationCommand) {
	t.Helper()
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_release BEFORE INSERT ON flow_receipts WHEN NEW.command_id='release' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleIntegrationReservation(context.Background(), command); err == nil {
		t.Fatal("missing rollback")
	}
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || !queue[0].Reserved {
		t.Fatal(queue, err)
	}
	if _, err := r.store.db.Exec("DROP TRIGGER fail_release"); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationReleaseConflictAllowsIndependentTask(t *testing.T) {
	r, c := conflictFixture(t, false)
	settleConflict(t, r, c)
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal("settled conflict did not atomically release target reservation", queue, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	queue, err = r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal("conflict reservation release was not durable across reopen", queue, err)
	}
	if err := r.Initialize(context.Background(), RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
	next, err := r.Claim(context.Background(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "next"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	runtime, err := r.QueryRuntime(context.Background(), "p", "goal-id")
	if err != nil || runtime.Tasks["task-id"] == TaskSucceeded {
		t.Fatal(runtime, err)
	}
}

func TestConflictWaitAllowsSameTargetSiblingPrepareAndReview(t *testing.T) {
	ctx := context.Background()
	r, conflict := conflictFixture(t, false)
	settleConflict(t, r, conflict)
	assertConflictPark(t, r, conflict, false)

	b := integrationBundle("sibling", "repo:refs/heads/main", 0)
	integrationReadyBundle(t, r, b)
	binding := reviewFixtureBinding()
	var prepareRun string
	for i, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		prepareRun = settleConflictWaitSiblingStage(t, ctx, r, b, binding, stage, []DevelopmentOutcome{DevelopmentClean, DevelopmentGatePassed, DevelopmentReviewPassed}[i], prepareRun)
	}

	parked, err := r.QueryRuntime(ctx, conflict.Project, "goal-id")
	if err != nil || parked.Tasks["task-id"] == TaskSucceeded {
		t.Fatal("conflicted task was completed by sibling progress", parked, err)
	}
	publish, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling-publish"})
	if err != nil || publish.Request == nil || publish.Request.WorkUnit != WorkID(DevelopmentPublish) || publish.Request.Integration == nil || !publish.Request.Integration.Reserved {
		t.Fatal("sibling publication was not serialized by the target reservation", publish, err)
	}
}

func settleConflictWaitSiblingStage(t *testing.T, ctx context.Context, r Root, b GoalBundle, binding ReviewBinding, stage DevelopmentStage, outcome DevelopmentOutcome, prepareRun string) string {
	t.Helper()
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling-" + string(stage)})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != WorkID(stage) {
		t.Fatalf("sibling %s: %+v %v", stage, claim, err)
	}
	result := developmentStageResult(*claim.Request, stage, outcome, "sibling-result-"+string(stage))
	prepareRun = populateConflictWaitSiblingEvidence(&result, *claim.Request, b, binding, stage, prepareRun)
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	receipt, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result))
	if err != nil {
		t.Fatalf("settle sibling %s: %v", stage, err)
	}
	if stage == DevelopmentReview && receipt.Readiness == nil {
		t.Fatal("sibling review did not produce publication readiness")
	}
	return prepareRun
}

func populateConflictWaitSiblingEvidence(result *SettleCommand, request ExecutionRequest, b GoalBundle, binding ReviewBinding, stage DevelopmentStage, prepareRun string) string {
	switch stage {
	case DevelopmentPrepare:
		prepareRun = request.RunID
		result.Outputs[0].Payload = canonicalJSON(struct{ Candidate ReviewCandidateReference }{binding.Candidate})
	case DevelopmentGate:
		result.Outputs[0].Payload = canonicalJSON(ReviewGateEvidence{Binding: binding, Outcome: "pass"})
	case DevelopmentReview:
		result.Outputs[0].Payload = canonicalJSON(ReviewVerdict{Binding: binding, Verdict: DevelopmentReviewPassed, Findings: []ReviewFinding{}})
		result.ReviewIntegration = &IntegrationCandidateEvidence{
			Binding:                 binding,
			IntegrationGitTargetKey: b.Tasks[0].Workflow.Development.IntegrationGitTargetKey,
			IntegrationBranchRef:    "refs/heads/main",
			ImplementationCommit:    strings.Repeat("d", 40),
			PrepareRun:              prepareRun,
		}
	}
	return prepareRun
}
