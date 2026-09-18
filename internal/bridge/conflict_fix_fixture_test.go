package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func conflictResultBundle() flow.GoalBundle {
	b := fixSettlementBundle()
	g := &b.Tasks[0].Graph
	seed := g.Nodes[0].ID
	var nodes []flow.Node
	for _, node := range g.Nodes {
		if node.ID != flow.NodeID(flow.DevelopmentFix) && node.ID != flow.NodeID(flow.DevelopmentFinalize) {
			nodes = append(nodes, node)
		}
	}
	g.Nodes = nodes
	var bindings []flow.DevelopmentNodeBinding
	for _, binding := range g.Development.Nodes {
		if binding.Stage != flow.DevelopmentFix && binding.Stage != flow.DevelopmentFinalize {
			bindings = append(bindings, binding)
		}
	}
	g.Development.Nodes = bindings
	var edges []flow.Edge
	for _, e := range g.Edges {
		if e.To == flow.NodeID(flow.DevelopmentFix) || e.From == flow.NodeID(flow.DevelopmentFix) || e.To == flow.NodeID(flow.DevelopmentFinalize) {
			continue
		}
		if e.From == flow.NodeID(flow.DevelopmentFinalize) && e.Kind == flow.Consumes && e.Output == "implementation" {
			e.From, e.Output = seed, "implementation"
		} else if e.From == flow.NodeID(flow.DevelopmentFinalize) {
			continue
		}
		edges = append(edges, e)
	}
	g.Edges = edges
	g.Development.IntegrationGitTargetKey = "repo:refs/heads/main"
	g.Development.ConflictAnalysis = &flow.ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "analysis", BudgetReference: "budget", MaxAnalyses: 1, Retry: flow.RetryPolicy{Revision: 1, OnExhausted: flow.ExhaustedPark}}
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
