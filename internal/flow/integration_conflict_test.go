package flow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func conflictFixture(t *testing.T, unknown bool) (Root, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	b.Tasks[0].Workflow.Development.ConflictAnalysis = &ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "maestro-conductor", BudgetReference: "conflict-investigation", MaxAnalyses: 3, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	integrationReadyBundle(t, r, b)
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	c := developmentStageResult(q, DevelopmentPrepare, DevelopmentConflict, "conflict-result")
	e := IntegrationConflictEvidence{PreparationRun: q.RunID, IntegrationBranchRef: "refs/heads/main", Head: strings.Repeat("a", 40), ImplementationCommit: strings.Repeat("b", 40), MergeBases: []string{strings.Repeat("c", 40)}, Strategy: "git-merge-tree-v1", Effect: "quarantined", Reference: ConflictReference{Object: "retained-conflict", Digest: sha256.Sum256([]byte("evidence"))}}
	c.Outputs[0].Payload = canonicalJSON(struct {
		Conflict         ConflictReference
		ConflictEvidence IntegrationConflictEvidence
	}{e.Reference, e})
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	c.Outputs[0].Sources = []string{q.Inputs["implementation"].ID, q.Inputs["target"].ID}
	if unknown {
		c.Class, c.EffectState = "effect_unknown", "unknown"
	}
	return r, c
}

func TestConflictInvestigationUsesCommonAnalysis(t *testing.T) {
	r, c := conflictFixture(t, false)
	settleConflict(t, r, c)
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	receipt, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: c.Project, Source: c.RunID, CommandID: "investigate-conflict"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: items[0].Source.Goal, CommandID: "claim-conflict-investigation"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != receipt.WorkUnit {
		t.Fatal(claim, err)
	}
	material, err := r.ReadClaimMaterial(t.Context(), *claim.Request)
	if err != nil || material.WorkUnit.Investigation == nil || material.WorkUnit.Investigation.Source.Conflict == nil {
		t.Fatal("dedicated conflict analysis escaped common workflow", material, err)
	}
	if material.WorkUnit.Investigation.Source.Conflict.Identity != items[0].Source.Conflict.Identity {
		t.Fatal("conflict evidence changed", material.WorkUnit.Investigation.Source.Conflict)
	}
}

func settleConflict(t *testing.T, r Root, c SettleCommand) SettleReceipt {
	t.Helper()
	joinExecutionFixture(t, r, c.Project, c.RunID)
	if c.EffectState == "unknown" {
		out, err := r.Settle(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	p, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIntegrationConflictCreatesCommonInvestigationAndReleasesSettledReservation(t *testing.T) {
	assertCommonConflictSource(t, false)
}

func TestIntegrationConflictJoinedUnknownEffectRetainsHistory(t *testing.T) {
	assertCommonConflictSource(t, true)
}

func TestConflictInvestigationParkReleasesSettledReservationWithoutSuccessor(t *testing.T) {
	r, c := conflictFixture(t, false)
	settleConflict(t, r, c)
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil {
		t.Fatal(items, err)
	}
	source := items[0].Source
	before := applyParkConflictPlan(t, r, c, source)
	after, err := r.QueryBundle(t.Context(), c.Project, source.Goal, 0)
	if err != nil || !sameWorkflowSpecification(after.Tasks[0].Workflow, before.Tasks[0].Workflow) {
		t.Fatal("non-resuming conflict plan created a successor graph", before.Tasks[0].Workflow.WorkflowRun, after.Tasks[0].Workflow.WorkflowRun, err)
	}
	state, err := r.QueryRuntime(t.Context(), c.Project, source.Goal)
	if err != nil || state.Snapshot.Units[source.WorkUnit].State != WorkParked || state.Tasks[source.Task] == TaskSucceeded {
		t.Fatal("parked conflict source was completed", state, err)
	}
	queue, err := r.QueryIntegrationQueue(t.Context(), source.Conflict.IntegrationGitTargetKey)
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal("settled conflict reservation was not released without a successor", queue, err)
	}
}

func applyParkConflictPlan(t *testing.T, r Root, c SettleCommand, source InvestigationSource) GoalBundle {
	t.Helper()
	analysis, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: c.Project, Source: source.Run, CommandID: "park-analysis"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: source.Goal, CommandID: "park-analysis-claim"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != analysis.WorkUnit {
		t.Fatal(claim, err)
	}
	plan := InvestigationPlan{Source: source.Run, ResultDigest: source.ResultDigest, ExpectedWorkflowRun: analysis.WorkflowRun, Guidance: "operator decision required"}
	payload, _ := json.Marshal(struct {
		Action        string
		Investigation InvestigationPlan
	}{"user_decision", plan})
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID, result.Outcome = "park-analysis-result", "park-analysis-result", "analyzed"
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: payload, Digest: sha256.Sum256(payload)}}
	receipt, err := r.Settle(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryBundle(t.Context(), c.Project, source.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := r.ApplyInvestigation(t.Context(), InvestigationCommand{
		Project: c.Project, CommandID: "park-conflict", Source: source.Run,
		AnalysisRun: claim.Request.RunID, Artifact: receipt.Artifacts["repair_proposal"].ID, Digest: sha256.Sum256(payload),
	})
	if err != nil || decision.Resumed || decision.Action != "user_decision" {
		t.Fatal(decision, err)
	}
	return before
}

func assertCommonConflictSource(t *testing.T, unknown bool) {
	t.Helper()
	r, c := conflictFixture(t, unknown)
	receipt := settleConflict(t, r, c)
	source := requireCommonConflictSource(t, r, c)
	n := *source.Conflict
	if n.RunID != c.RunID || n.Evidence.Head != strings.Repeat("a", 40) || n.WorkflowRun == "" || n.IntegrationGitTargetKey != "repo:refs/heads/main" {
		t.Fatal(n)
	}
	assertPreservedConflictEvidence(t, r, n)
	assertConflictPark(t, r, c, unknown)
	r = reopenDevelopmentDatabase(t, r)
	replay, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{})
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatal(replay, err)
	}
	c.CommandID = "resend"
	if _, err = r.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	again, err := r.QueryInvestigations(t.Context(), "p")
	if err != nil || len(again) != 1 || again[0].Source.ResultDigest != source.ResultDigest {
		t.Fatal("settlement replay duplicated common source", again, err)
	}
	assertConflictPark(t, r, c, unknown)
}

func requireCommonConflictSource(t *testing.T, r Root, c SettleCommand) InvestigationSource {
	t.Helper()
	items, err := r.QueryInvestigations(t.Context(), c.Project)
	if err != nil || len(items) != 1 || items[0].Source.Run != c.RunID || items[0].Source.Conflict == nil {
		t.Fatal("common conflict investigation source", items, err)
	}
	return items[0].Source
}

func assertPreservedConflictEvidence(t *testing.T, r Root, n IntegrationConflictNotification) {
	t.Helper()
	pending, err := r.QueryIntegrationConflicts(context.Background(), "p", true)
	if err != nil || len(pending) != 0 {
		t.Fatal("common source must be the sole current conflict consumer", pending, err)
	}
	all, err := r.QueryIntegrationConflicts(context.Background(), "p", false)
	if err != nil || len(all) != 1 || all[0].Receipt == nil || all[0].Receipt.Incident != n.Identity {
		t.Fatal("preserved conflict evidence/receipt", all, err)
	}
}

func assertConflictPark(t *testing.T, r Root, c SettleCommand, unknown bool) {
	t.Helper()
	var node, task, run string
	err := r.store.db.QueryRow(`SELECT n.state,t.state,r.state FROM flow_tasks t JOIN flow_work_progress n ON n.project=t.project AND n.workflow_id=t.workflow_id JOIN flow_execution_records r ON r.project=n.project AND r.work_unit=n.id WHERE r.id=?`, c.RunID).Scan(&node, &task, &run)
	if err != nil || node != "parked" || task != "parked" || run == "succeeded" {
		t.Fatal(node, task, run, err)
	}
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || len(queue) != 1 || queue[0].Reserved {
		t.Fatal(queue, err)
	}
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: c.Project, RunID: c.RunID}) {
		t.Fatal("joined conflict retained occupancy")
	}
	var effect string
	if err := r.store.db.QueryRow(`SELECT json_extract(result,'$.EffectState') FROM flow_execution_observations WHERE project=? AND run_id=?`, c.Project, c.RunID).Scan(&effect); err != nil || (effect == "unknown") != unknown {
		t.Fatal("original effect history changed", effect, err)
	}
}
