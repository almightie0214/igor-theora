package flow

import (
	"reflect"
	"testing"
)

func taskCompletionRestartFixture(t *testing.T, mutations ...func(*GoalBundle)) (Root, TaskCompletionRecoveryCommand, NodeID) {
	t.Helper()
	return taskCompletionRestartAnalysisFixture(t, "fatal_failure", mutations...)
}

func taskCompletionRestartAnalysisFixture(t *testing.T, analysisClass string, mutations ...func(*GoalBundle)) (Root, TaskCompletionRecoveryCommand, NodeID) {
	t.Helper()
	b := prerequisiteBundle()
	b.Tasks[0].Graph.Development.ConflictAnalysis.InvestigateStops = true
	for _, mutate := range mutations {
		mutate(&b)
	}
	r, stop := prerequisiteBlockedBundle(t, b)
	stop.Prerequisite, stop.Stop.MissingPrerequisite = nil, nil
	stop.Reason = "work_blocked"
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	a, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: b.Project, Source: stop.RunID, CommandID: "fresh-investigate"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-analysis"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	failed := successResult(*claim.Request)
	failed.CommandID, failed.ResultID = "fresh-analysis-failed", "fresh-analysis-failed"
	failed.Class, failed.Outcome, failed.Outputs = analysisClass, "", nil
	if _, err = r.Settle(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	caller := ownerWakeCaller(*claim.Request)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}, StartExact)
	start := startFromPreview(t, r, caller, preview, "fresh-start")
	p := start.Paths[0]
	lineage, err := r.QueryTaskCompletionLineage(t.Context(), b.Project, b.ID, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	c := TaskCompletionRecoveryCommand{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID, CommandID: "fresh-recovery", PathReference: p.Reference, ExpectedRevision: lineage.Graph, IntentDigest: p.IntentDigest, ScopeRevision: p.ScopeRevision, HoldGeneration: p.HoldGeneration, SourceNode: "B", SourceRun: stop.RunID, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: []WorkRecoverySource{{Node: "B", Runs: []string{stop.RunID}}}}}
	for _, run := range lineage.Runs {
		if run.Run == stop.RunID {
			c.ResultDigest = run.ResultDigest
		}
	}
	return r, c, a.Node
}

func TestTaskCompletionRestartRetiresFailedInvestigationAndClaimsFresh(t *testing.T) {
	r, c, analysis := taskCompletionRestartFixture(t)
	before, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if out.Revision.Revision != c.ExpectedRevision.Revision+1 {
		t.Fatal(out)
	}
	after, err := r.QueryTaskCompletionLineage(t.Context(), c.Project, c.Goal, c.Task)
	if err != nil || !reflect.DeepEqual(before.Runs, after.Runs) {
		t.Fatal("history rewritten", after, err)
	}
	for _, node := range []NodeID{c.SourceNode, analysis} {
		var state NodeState
		if err = r.store.db.QueryRow(`SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.Project, out.Revision.ID, out.Revision.Revision, node).Scan(&state); err != nil || state != NodeSkipped {
			t.Fatal(node, state, err)
		}
	}
	assertOriginalRestartProjection(t, r, c, analysis)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh-implement"})
	if err != nil || claim.Request == nil || claim.Request.Node != out.Implement {
		t.Fatal(claim, err)
	}
	assertFreshRestartProvenance(t, r, c, out, *claim.Request)
}

func assertOriginalRestartProjection(t *testing.T, r Root, c TaskCompletionRecoveryCommand, analysis NodeID) {
	t.Helper()
	for node, want := range map[NodeID]NodeState{c.SourceNode: NodeParked, analysis: NodeFailed} {
		var state NodeState
		if err := r.store.db.QueryRow(`SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.Project, c.ExpectedRevision.ID, c.ExpectedRevision.Revision, node).Scan(&state); err != nil || state != want {
			t.Fatal("original projection rewritten", node, state, err)
		}
	}
}

func assertFreshRestartProvenance(t *testing.T, r Root, c TaskCompletionRecoveryCommand, out TaskCompletionRecoveryReceipt, q ExecutionRequest) {
	t.Helper()
	if q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || len(q.Checkpoint) != 0 {
		t.Fatal("old continuation resurrected", q)
	}
	if !reflect.DeepEqual(q.FreshRecovery, &out.Recovery) {
		t.Fatal("fresh accounting lineage missing", q)
	}
	current := mustQueryBundle(t, r, c.Project, c.Goal)
	for _, binding := range lineageTask(current, c.Task).Graph.Development.Nodes {
		if binding.Round != 1 {
			t.Fatal("operational recovery advanced semantic round", binding)
		}
	}
}
