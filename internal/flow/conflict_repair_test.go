package flow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func sealRepair(c ConflictRepairCommand) ConflictRepairCommand {
	c.CommandID, c.Digest = "", [32]byte{}
	c.Digest = sha256.Sum256(canonicalJSON(c))
	c.CommandID = c.Incident + "/repair/" + hex.EncodeToString(c.Digest[:])
	return c
}

func repairFixture(t *testing.T, action ConflictRepairAction) (Root, ConflictRepairCommand) {
	t.Helper()
	r, request := analysisBundleFixture(t, func(b *GoalBundle) {
		b.Tasks[0].Graph.Development.ConflictRepair = &ConflictRepairPolicy{
			PolicyReference: "policy/v1", ScopeReference: "scope/v1", AuthorityReference: "authority/v1", BudgetReference: "budget/v1", MaxRepairs: 2,
			Allowed: []ConflictRepairAction{ConflictReprepare, ConflictOriginalImplementer, ConflictIsolatedFixer},
		}
	})
	ctx := context.Background()
	receipt, err := r.RequestConflictAnalysis(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: request.Project, Goal: request.Goal, CommandID: "claim-analysis", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "accepted-analysis", "accepted-analysis"
	result.Outcome = "analyzed"
	data := []byte(`{"proposal":"repair"}`)
	result.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: data, Digest: sha256.Sum256(data)}}
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	out, err := r.QueryConflictAnalysis(ctx, request.Project, request.Notification)
	if err != nil {
		t.Fatal(err)
	}
	ns, err := r.QueryIntegrationConflicts(ctx, request.Project, false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	c := ConflictRepairCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, Incident: request.Incident, Notification: n.Identity, SourceRevision: n.Revision, ExpectedRevision: receipt.Revision, Target: n.IntegrationGitTargetKey, ExpectedHead: n.Evidence.Head, AnalysisRun: out.AcceptedRun, ProposalArtifact: out.Proposal.Binding.ID, ProposalDigest: out.Proposal.Digest, PolicyReference: "policy/v1", ScopeReference: "scope/v1", AuthorityReference: "authority/v1", BudgetReference: "budget/v1", Action: action, Reason: "policy_authorized"}
	return r, sealRepair(c)
}

func TestConflictRepairReprepareAtomicReplay(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	ctx := context.Background()
	before, err := r.QueryBundle(ctx, c.Project, c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.ApplyConflictRepair(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Nodes) != 4 || first.Revision.Revision != c.ExpectedRevision.Revision+1 {
		t.Fatal(first)
	}
	after, err := r.QueryRuntime(ctx, c.Project, c.Goal)
	if err != nil {
		t.Fatal(err)
	}
	g := after.Snapshot.Bundle.Tasks[0].Graph
	if g.CompletionNodes[0] == before.Tasks[0].Graph.CompletionNodes[0] || after.Tasks[c.Task] == TaskSucceeded {
		t.Fatal("completion was not fenced")
	}
	if after.Snapshot.Nodes[g.CompletionNodes[0]].State != NodeParked {
		t.Fatal("Publish must stay parked")
	}
	r = reopenDevelopmentDatabase(t, r)
	again, err := r.ApplyConflictRepair(ctx, c)
	if err != nil || string(canonicalJSON(first)) != string(canonicalJSON(again)) {
		t.Fatal(again, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_conflict_repairs").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
