package bridge

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestMissingConductorScope(t *testing.T) {
	ctx := context.Background()
	s, analysis := missingConductorSession(t)
	material, err := s.material(ctx)
	if err != nil {
		t.Fatal(err)
	}
	delete(material.resources["goal"], analysis)
	_, err = s.rt.root.flow.PreviewExecutionScope(ctx, flow.ScopePreviewRequest{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}, Resources: material.resources})
	if err == nil || !strings.Contains(err.Error(), "missing dependency-ready Node scope") {
		t.Fatal("scope coverage fence was relaxed", err)
	}
	batch, _, err := s.dispatch(ctx, 2)
	if err != nil {
		t.Fatalf("project dispatch blocked independent Task: %v", err)
	}
	assertMissingConductorBatch(t, batch, analysis)
	assertMissingConductorSettlement(t, s.rt, analysis)
}

func assertMissingConductorBatch(t *testing.T, batch *flow.DispatchBatch, analysis flow.NodeID) {
	t.Helper()
	if batch == nil || len(batch.Runs) != 2 {
		t.Fatalf("analysis and independent input were not both claimed: %#v", batch)
	}
	seen := map[flow.NodeID]bool{}
	for _, run := range batch.Runs {
		seen[run.Request.Node] = true
		select {
		case result := <-run.Done:
			if run.Request.Node == analysis {
				if result.Err == nil || result.Receipt.RunID == "" {
					t.Fatal("missing Conductor was not settled as its own admission failure", result)
				}
			} else if result.Err != nil {
				t.Fatal("independent input failed", result.Err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("dispatch did not settle")
		}
	}
	if !seen[analysis] || !seen["independent-task-input"] {
		t.Fatal("unexpected claimed Nodes", seen)
	}
}

// Use the existing real-Git conflict fixture, then ordinary Flow analysis and
// project scope commands. No model run or alternative executor is introduced.
func missingConductorSession(t *testing.T) (*developmentSession, flow.NodeID) {
	t.Helper()
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = 2
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	current := crewRuntimeFixture(t)
	agents := current.Registry.Agents[:0]
	for _, agent := range current.Registry.Agents {
		if agent.Role != crew.RoleConductor {
			agents = append(agents, agent)
		}
	}
	current.Registry.Agents = agents
	if _, err := rt.root.crew.Publish(ctx, current); err != nil {
		t.Fatal(err)
	}
	_, workspace := conflictResultSeed(t, rt.root.flow)
	ns, err := rt.root.flow.QueryIntegrationConflicts(ctx, "project", false)
	if err != nil || len(ns) != 1 {
		t.Fatal(ns, err)
	}
	n := ns[0]
	items, err := rt.root.flow.QueryInvestigations(ctx, n.Project)
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil || items[0].Source.Conflict.Identity != n.Identity {
		t.Fatal(items, err)
	}
	analysis, err := rt.root.flow.RequestInvestigation(ctx, flow.InvestigationRequest{Project: n.Project, Source: n.RunID, CommandID: "missing-conductor-analysis"})
	if err != nil {
		t.Fatal(err)
	}
	independent := flow.GoalBundle{Project: "project", ID: "independent", Key: "independent", Objective: "independent work", Graph: flow.GraphRevision{ID: "independent-goal", Revision: 1}, Tasks: []flow.Task{{ID: "independent-task", Key: "independent-task", Objective: "independent input", Description: "remain claimable when Conductor is missing", Graph: authoringDevelopmentGraph("independent-task", n.IntegrationGitTargetKey)}}}
	if _, err := rt.root.flow.Publish(ctx, flow.PublishCommand{Project: "project", CommandID: "independent-publish", Bundle: independent}); err != nil {
		t.Fatal(err)
	}
	preview, err := rt.root.flow.PreviewExecutionScope(ctx, flow.ScopePreviewRequest{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.root.flow.ApproveExecutionScope(ctx, flow.ApproveExecutionScopeCommand{Project: "project", CommandID: "include-independent", Selection: preview.Selection, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}); err != nil {
		t.Fatal(err)
	}
	s := &developmentSession{rt: rt, config: DevelopmentSessionConfig{Capacity: 2, API: LocalAPIConfig{Project: "project", Development: &ProjectDevelopmentConfig{GitRepository: workspace.GitRepository, WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(), IntegrationGitTarget: studio.IntegrationGitTarget{RepositoryRefKey: n.IntegrationGitTargetKey}}}}}
	return s, analysis.Node
}

func assertMissingConductorSettlement(t *testing.T, rt *bridgeRuntime, analysis flow.NodeID) {
	t.Helper()
	ctx := context.Background()
	state, err := rt.root.flow.QueryRuntime(ctx, "project", "goal")
	if err != nil || state.Nodes[analysis].RunState != "suspended" || state.Observation.ActiveSlots != 0 || state.Observation.QuarantinedSlots != 0 {
		t.Fatal("missing Role lost local settlement", state.Nodes[analysis], err)
	}
	other, err := rt.root.flow.QueryRuntime(ctx, "project", "independent")
	if err != nil || other.Nodes["independent-task-input"].RunState != "succeeded" {
		t.Fatal("independent Task did not advance", other.Nodes, err)
	}
	runs, err := rt.agents.store.QueryExecution(ctx, "project", 0, 20)
	if err != nil || len(runs.Runs) != 0 {
		t.Fatal("missing Conductor invoked Studio", runs.Runs, err)
	}
}
