package flow

import (
	"context"
	"testing"
	"time"
)

func readinessRetryBundle() GoalBundle {
	b := integrationBundle("p", "repo/main", 0)
	g := &b.Tasks[0].Graph
	for i := range g.Development.Executors {
		if g.Development.Executors[i].Stage == DevelopmentPublish {
			g.Development.Executors[i].Policy.MaxRetries = 1
			g.Development.Executors[i].Policy.RetryDelay = time.Second
		}
	}
	for i := range g.Nodes {
		if g.Nodes[i].ID == NodeID(DevelopmentPublish) {
			g.Nodes[i] = developmentNodeFor(*g, DevelopmentExpansionNode{ID: g.Nodes[i].ID, Stage: DevelopmentPublish})
		}
	}
	for _, original := range append([]DevelopmentNodeBinding{}, g.Development.Nodes...) {
		original.ID = NodeID("z-" + string(original.ID))
		original.BranchID = "sibling"
		g.Development.Nodes = append(g.Development.Nodes, original)
		g.Nodes = append(g.Nodes, developmentNodeFor(*g, DevelopmentExpansionNode{ID: original.ID, Stage: original.Stage}))
	}
	for _, edge := range append([]Edge{}, g.Edges...) {
		edge.To = NodeID("z-" + string(edge.To))
		if edge.From != "seed" {
			edge.From = NodeID("z-" + string(edge.From))
		}
		g.Edges = append(g.Edges, edge)
	}
	fix := developmentNodeFor(*g, DevelopmentExpansionNode{ID: "z-fix", Stage: DevelopmentFix})
	finalizer := developmentNodeFor(*g, DevelopmentExpansionNode{ID: "z-finalize", Stage: DevelopmentFinalize})
	g.Nodes = append(g.Nodes, fix, finalizer)
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: fix.ID, Stage: DevelopmentFix, BranchID: "sibling", Round: 1})
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: finalizer.ID, Stage: DevelopmentFinalize, BranchID: "sibling", Round: 1})
	for _, port := range fix.Inputs {
		g.Edges = append(g.Edges, Edge{From: "seed", To: fix.ID, Kind: Consumes, Input: port.Name, Output: port.Name})
	}
	for i := range g.Edges {
		if g.Edges[i].To == "z-prepare_integration" && g.Edges[i].Input == "implementation" {
			g.Edges[i].From = finalizer.ID
		}
	}
	g.Edges = append(g.Edges,
		Edge{From: fix.ID, To: finalizer.ID, Kind: Consumes, Input: "submission", Output: "submission"},
		Edge{From: fix.ID, To: finalizer.ID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		Edge{From: finalizer.ID, To: "z-prepare_integration", Kind: OnOutcome, Outcome: string(DevelopmentFinalized)},
	)
	g.CompletionNodes = append(g.CompletionNodes, "z-publish_integration")
	return b
}

func TestIntegrationReadinessRetrySurvivesSiblingRevision(t *testing.T) {
	for _, effect := range []string{"settled", "unknown"} {
		t.Run(effect, func(t *testing.T) {
			ctx := context.Background()
			r := integrationRoot(t)
			now := time.Now()
			r.store.runtime.policy.Now = func() time.Time { return now }
			r, ready := integrationReadinessBundleFixture(t, r, readinessRetryBundle(), reviewFixtureBinding())
			q := readinessRetryClaim(t, r, "publish-first", NodeID(DevelopmentPublish))
			failed := SettleCommand{Project: q.Project, CommandID: "safe-failure", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: "safe-failure", Class: "retryable_failure", EffectState: effect, ReplayClass: ReplaySideEffectFree}
			if _, err := r.Settle(ctx, failed); err != nil {
				t.Fatal(err)
			}
			sibling := readinessRetryClaim(t, r, "sibling", "z-fix")
			result := developmentStageResult(sibling, DevelopmentFix, DevelopmentSubmitted, "sibling-result")
			if _, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result)); err != nil {
				t.Fatal(err)
			}
			finalizer := readinessRetryClaim(t, r, "sibling-finalize", "z-finalize")
			finalized := developmentStageResult(finalizer, DevelopmentFinalize, DevelopmentFinalized, "sibling-finalized")
			if _, err := r.SettleDevelopment(ctx, finalized, developmentApplication(t, r, finalized)); err != nil {
				t.Fatal(err)
			}
			assertReadinessRetryProjection(t, r, effect)
			now = now.Add(2 * time.Second)
			if effect == "unknown" {
				claim, err := r.Claim(ctx, ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "unknown-retry"})
				if err != nil || claim.Request != nil {
					t.Fatal(claim, err)
				}
				return
			}
			retry := readinessRetryClaim(t, r, "publish-retry", ready.Node)
			if retry.RunID == q.RunID || retry.ExecutionGraph.Revision <= q.ExecutionGraph.Revision {
				t.Fatal("retry did not cross sibling revision", retry)
			}
			admission, err := r.AdmitIntegration(ctx, AdmitIntegrationCommand{CommandID: "retry-intent", Request: retry, Candidate: ready.Candidate})
			if err != nil || !admission.MutationAllowed {
				t.Fatal(admission, err)
			}
		})
	}
}

func readinessRetryClaim(t *testing.T, r Root, id string, node NodeID) ExecutionRequest {
	t.Helper()
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: id, ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	if claim.Request.Node != node {
		t.Fatal("unexpected claim", claim.Request.Node, node)
	}
	return *claim.Request
}

func assertReadinessRetryProjection(t *testing.T, r Root, effect string) {
	t.Helper()
	var state string
	err := r.store.db.QueryRow(`SELECT n.state FROM flow_nodes n JOIN flow_tasks t ON t.project=n.project AND t.id=n.task_id AND t.graph_id=n.graph_id AND t.graph_revision=n.graph_revision WHERE t.project='p' AND t.id='task-id' AND n.id=?`, DevelopmentPublish).Scan(&state)
	want := "pending"
	if effect == "unknown" {
		want = "parked"
	}
	if err != nil || state != want {
		t.Fatalf("Publish after sibling revision: state=%s want=%s err=%v", state, want, err)
	}
}
