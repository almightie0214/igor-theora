package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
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
			if _, err := r.store.db.Exec("INSERT INTO flow_execution_resources(project,run_id,resources) VALUES(?,?,?) ON CONFLICT(project,run_id) DO UPDATE SET resources=excluded.resources", c.Project, c.RunID, canonicalJSON(scope)); err != nil {
				t.Fatal(err)
			}
			joinExecutionFixture(t, r, c.Project, c.RunID)
			assertUnknownConflictReleaseRollback(t, r, c)
			settleConflict(t, r, c)
			out := automaticConflictRelease(t, r, conflictReleaseCommand(t, r))
			if !out.Released || out.TargetQuarantined || len(out.Quarantined) != 0 {
				t.Fatal(out)
			}
			var raw []byte
			if err := r.store.db.QueryRow("SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?", c.Project, c.RunID).Scan(&raw); err != nil || string(raw) != string(canonicalJSON(scope)) {
				t.Fatal("history changed", err)
			}
			integrationReady(t, r, "sibling", "repo:refs/heads/main", 0)
			work := currentFixtureWork(t, r, ExecutionRequest{Project: "sibling", Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentPrepare))
			next, err := r.Claim(t.Context(), ClaimCommand{Project: "sibling", Goal: "goal-id", CommandID: "sibling", Resources: map[WorkID]ExecutionResources{work: {EffectKeys: []string{"private-checkout"}}}})
			if err != nil || next.Request == nil {
				t.Fatal("joined unknown history blocked sibling", next, err)
			}
		})
	}
}

func assertUnknownConflictReleaseRollback(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	findingSQL(t, r, `CREATE TRIGGER fail_release BEFORE INSERT ON flow_integration_releases BEGIN SELECT RAISE(ABORT,'injected'); END`)
	if _, err := r.Settle(t.Context(), c); err == nil {
		t.Fatal("release fault ignored")
	}
	queue, err := r.QueryIntegrationQueue(t.Context(), "repo:refs/heads/main")
	if err != nil || !queue[0].Reserved {
		t.Fatal("partial reservation release", queue, err)
	}
	var releases int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_releases").Scan(&releases); err != nil || releases != 0 {
		t.Fatal(releases, err)
	}
	findingSQL(t, r, "DROP TRIGGER fail_release")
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
	if err := r.Initialize(context.Background(), RuntimePolicy{}); err != nil {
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
	if err != nil || publish.Request == nil || publish.Request.Integration == nil || !publish.Request.Integration.Reserved {
		t.Fatal("sibling publication was not serialized by the target reservation", publish, err)
	}
}

func settleConflictWaitSiblingStage(t *testing.T, ctx context.Context, r Root, b GoalBundle, binding ReviewBinding, stage DevelopmentStage, outcome DevelopmentOutcome, prepareRun string) string {
	t.Helper()
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling-" + string(stage)})
	if err != nil || claim.Request == nil {
		t.Fatalf("sibling %s: %+v %v", stage, claim, err)
	}
	assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(stage))
	result := developmentStageResult(*claim.Request, stage, outcome, "sibling-result-"+string(stage))
	prepareRun = populateConflictWaitSiblingEvidence(&result, *claim.Request, b, binding, stage, prepareRun)
	result.Outputs[0].Digest = sha256.Sum256(result.Outputs[0].Payload)
	joinExecutionFixture(t, r, result.Project, result.RunID)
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
