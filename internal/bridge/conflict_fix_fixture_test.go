package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func conflictResultAssignment(t *testing.T, r flow.Root, mode flow.ConflictRepairAction, implementation studio.ImplementationReference, previous string) flow.ConflictRepairReceipt {
	t.Helper()
	ctx := context.Background()
	ns, err := r.QueryIntegrationConflicts(ctx, "project", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	analysis, err := r.RequestConflictAnalysis(ctx, flow.RequestConflictAnalysisCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, CommandID: "analysis", Notification: n.Identity, SourceRevision: n.Revision, ExpectedRevision: n.Revision, Incident: "incident", BudgetReference: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	q := harnessClaim(t, r, "claim-analysis")
	c := fakeResult(q)
	c.Outcome = "analyzed"
	raw := []byte(`{"proposal":"repair"}`)
	c.Outputs = []flow.ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Payload: raw, Digest: sha256.Sum256(raw)}}
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	out, err := r.QueryConflictAnalysis(ctx, n.Project, n.Identity)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(implementation)
	repair := flow.ConflictRepairCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, Incident: "incident", Notification: n.Identity, SourceRevision: n.Revision, ExpectedRevision: analysis.Revision, Target: n.IntegrationGitTargetKey, ExpectedHead: n.Evidence.Head, AnalysisRun: out.AcceptedRun, ProposalArtifact: out.Proposal.Binding.ID, ProposalDigest: out.Proposal.Digest, PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "budget", Action: mode, Reason: "policy_authorized"}
	// The retained implementation producer is the seed Run in this adapter fixture.
	repair.Assignment = &flow.ConflictFixAssignment{Mode: flow.FixMode(mode), Lineage: flow.FixLineage{Project: string(n.Project), Goal: string(n.Goal), Task: string(n.Task), SourceRun: out.AcceptedRun, PreviousRun: "previous-studio", PreviousNodeRun: previous, FinalizationNodeRun: "finalization-run", ImplementationDigest: sha256.Sum256(raw)}}
	raw, _ = json.Marshal(repair)
	repair.Digest = sha256.Sum256(raw)
	repair.CommandID = repair.Incident + "/repair/" + hex.EncodeToString(repair.Digest[:])
	receipt, err := r.ApplyConflictRepair(ctx, repair)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func conflictResultBundle() flow.GoalBundle {
	b := fixSettlementBundle()
	g := &b.Tasks[0].Graph
	g.Nodes = append(g.Nodes[:1], g.Nodes[2:]...)
	g.Development.Nodes = g.Development.Nodes[1:]
	var edges []flow.Edge
	for _, e := range g.Edges {
		if e.To == "fix" || (e.From == "fix" && e.Kind != flow.Consumes) {
			continue
		}
		if e.From == "fix" {
			e.From = g.Nodes[0].ID
		}
		edges = append(edges, e)
	}
	g.Edges = edges
	g.Development.IntegrationGitTargetKey = "repo:refs/heads/main"
	g.Development.ConflictAnalysis = &flow.ConflictAnalysisPolicy{ExecutorKey: "analysis", BudgetReference: "budget", MaxAnalyses: 1, Retry: flow.RetryPolicy{Revision: 1, OnExhausted: flow.ExhaustedPark}}
	g.Development.ConflictRepair = &flow.ConflictRepairPolicy{PolicyReference: "policy", ScopeReference: "scope", AuthorityReference: "authority", BudgetReference: "budget", MaxRepairs: 2, Allowed: []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer}}
	return b
}

func conflictResultSeed(t *testing.T, r flow.Root) (studio.ImplementationReference, studio.WorktreeReceipt) {
	t.Helper()
	ctx := context.Background()
	_, candidate, port := preparationFixture(t)
	b := conflictResultBundle()
	if _, err := r.Publish(ctx, flow.PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, r, b.Project)
	q := harnessClaim(t, r, "seed")
	old, err := studio.ReadImplementation(ctx, candidate.Workspace.GitRepository, candidate.Implementation)
	if err != nil {
		t.Fatal(err)
	}
	origin := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	w, err := studio.AllocateWorktree(ctx, studio.WorktreeCommand{Origin: origin, GitRepository: candidate.Workspace.GitRepository, Root: candidate.Workspace.Root, BaseCommit: old.Commit}, port)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := studio.CaptureImplementation(ctx, studio.ImplementationCommand{Worktree: w, Commit: old.Commit, SourceAgentRun: "agent-run", Finalization: studio.ImplementationFinalization{Node: "finalize", RunID: "finalize-run", Epoch: 1}}, port)
	if err != nil {
		t.Fatal(err)
	}
	c := fakeResult(q)
	c.Outputs = nil
	for _, p := range b.Tasks[0].Graph.Nodes[0].Outputs {
		raw := []byte(p.Name)
		if p.Name == "implementation" {
			raw, _ = json.Marshal(ref)
		}
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	prepare := harnessClaim(t, r, "prepare")
	candidate.Implementation = ref
	candidate.Workspace.Origin = origin
	candidate.Workspace.Origin.Node, candidate.Workspace.Origin.RunID = string(prepare.Node), prepare.RunID
	candidate.Workspace.Origin.Epoch, candidate.Workspace.Origin.ClaimToken = prepare.Epoch, prepare.ClaimToken
	evidence, err := PrepareIntegrationEvidence(ctx, prepare, candidate, port)
	if err != nil || evidence.Conflict == nil {
		t.Fatal(evidence, err)
	}
	c = fakeResult(prepare)
	c, err = flow.CompleteDevelopmentPrepareResult(c, prepare, evidence)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, flow.DevelopmentExpansionApplication{Plan: plan}); err != nil {
		t.Fatal(err)
	}
	return ref, w
}
