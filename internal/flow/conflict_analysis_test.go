package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"testing"
	"time"
)

func analysisFixture(t *testing.T) (Root, RequestConflictAnalysisCommand) {
	t.Helper()
	return analysisBundleFixture(t, nil)
}

func analysisBundleFixture(t *testing.T, configure func(*GoalBundle)) (Root, RequestConflictAnalysisCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	b.Tasks[0].Graph.Development.ConflictAnalysis = &ConflictAnalysisPolicy{ExecutorKey: "maestro-conductor", BudgetReference: "project-policy/analysis-v1", MaxAnalyses: 1, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	if configure != nil {
		configure(&b)
	}
	integrationReadyBundle(t, r, b)
	q, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: b.ID, CommandID: "prepare"})
	if err != nil || q.Request == nil {
		t.Fatal(q, err)
	}
	_, sample := conflictFixture(t, false)
	c := developmentStageResult(*q.Request, DevelopmentPrepare, DevelopmentConflict, "conflict-result")
	var payload struct {
		Conflict         ConflictReference
		ConflictEvidence IntegrationConflictEvidence
	}
	if err := decodeReviewJSON(sample.Outputs[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	payload.ConflictEvidence.PreparationRun = q.Request.RunID
	c.Outputs[0].Payload = canonicalJSON(payload)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	c.Outputs[0].Sources = []string{q.Request.Inputs["implementation"].ID, q.Request.Inputs["target"].ID}
	settleConflict(t, r, c)
	ns, err := r.QueryIntegrationConflicts(context.Background(), "p", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	return r, RequestConflictAnalysisCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, CommandID: "analysis", Notification: n.Identity, SourceRevision: n.Revision, ExpectedRevision: n.Revision, Incident: "incident", BudgetReference: "project-policy/analysis-v1"}
}

func TestConflictAnalysisAdmissionReplayAndCompletion(t *testing.T) {
	ctx := context.Background()
	r, c := analysisFixture(t)
	before, err := r.QueryBundle(ctx, "p", c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.RequestConflictAnalysis(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	c.CommandID = "analysis-replayed"
	again, err := r.RequestConflictAnalysis(ctx, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal(again, err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: c.Goal, CommandID: "analysis-claim", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil || claim.Request.Node != first.Node {
		t.Fatal(claim, err)
	}
	material, err := r.ReadClaimMaterial(ctx, *claim.Request)
	if err != nil || material.Node.ConflictAnalysis == nil || material.Node.ConflictAnalysis.Source.Identity != c.Notification {
		t.Fatal(material, err)
	}
	other, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: c.Goal, CommandID: "duplicate-claim"})
	if err != nil || other.Request != nil {
		t.Fatal(other, err)
	}
	assertAnalysisCompletion(t, r, c, first, *claim.Request, before)
}

func assertAnalysisCompletion(t *testing.T, r Root, c RequestConflictAnalysisCommand, first ConflictAnalysisReceipt, q ExecutionRequest, before GoalBundle) {
	t.Helper()
	ctx := context.Background()
	result := successResult(q)
	result.CommandID, result.ResultID = "analysis-result", "analysis-result"
	result.Outcome = "analyzed"
	data := []byte(`{"proposal":"park"}`)
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: data, Digest: sha256.Sum256(data)}}
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	runtime, err := r.QueryRuntime(ctx, "p", c.Goal)
	if err != nil || runtime.Tasks[c.Task] != TaskParked || runtime.Snapshot.Nodes[first.Node].State != NodeSucceeded {
		t.Fatal(runtime, err)
	}
	if !reflect.DeepEqual(before.Tasks[0].Graph.CompletionNodes, runtime.Snapshot.Bundle.Tasks[0].Graph.CompletionNodes) {
		t.Fatal("Publish completion replaced")
	}
	out, err := r.QueryConflictAnalysis(ctx, c.Project, c.Notification)
	if err != nil || out.Proposal == nil || out.AcceptedRun != q.RunID || !reflect.DeepEqual(out.Proposal.Payload, data) {
		t.Fatal(out, err)
	}
	if _, err := r.QueryConflictAnalysis(ctx, "foreign", c.Notification); err == nil {
		t.Fatal("cross-project query")
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_conflict_analyses").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
