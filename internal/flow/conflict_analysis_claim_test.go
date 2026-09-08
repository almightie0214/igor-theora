package flow

import (
	"context"
	"testing"
)

func TestConflictAnalysisWaitAllowsIndependentClaims(t *testing.T) {
	ctx := context.Background()
	r, c := analysisBundleFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Graph
		for i := range g.Nodes {
			if g.Nodes[i].ID == NodeID(DevelopmentPrepare) {
				g.Nodes[i].Key = "!first-prepare"
			}
		}
		for _, id := range []NodeID{"independent-a", "independent-b"} {
			g.Nodes = append(g.Nodes, Node{ID: id, Key: NodeKey("!" + string(id)), ExecutorKey: "worker", Outcomes: []string{"ok"}, Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}})
			g.Edges = append(g.Edges, Edge{From: "seed", To: id, Kind: RequiresSuccess}, Edge{From: id, To: NodeID(DevelopmentPublish), Kind: RequiresSuccess})
		}
	})
	a, err := r.RequestConflictAnalysis(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Both independent Nodes sort ahead of analysis. The second Claim must scan
	// past the now-blocked analysis candidate without losing its ready sibling.
	for _, id := range []NodeID{"independent-a", "independent-b"} {
		q, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: string(id)})
		if err != nil || q.Request == nil || q.Request.Node != id {
			t.Fatal(q, err)
		}
	}
	q, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "analysis-waits"})
	if err != nil || q.Request != nil || q.Reason != "integration_wait" {
		t.Fatal(q, err)
	}
	state, err := r.QueryConflictAnalysis(ctx, c.Project, c.Notification)
	if err != nil || state.State != NodePending || state.Receipt != a {
		t.Fatal(state, err)
	}
}

func TestConflictAnalysisClaimPropagatesCorruptEvidence(t *testing.T) {
	r, c := analysisFixture(t)
	if _, err := r.RequestConflictAnalysis(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	analysisSQL(t, r, `UPDATE flow_runs SET result='{' WHERE node_id='prepare_integration'`)
	q, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "corrupt-analysis-claim"})
	if err == nil || q.Request != nil {
		t.Fatal("corrupt evidence was treated as a wait", q, err)
	}
}

func TestConflictAnalysisClaimRechecksEffects(t *testing.T) {
	r, c := analysisFixture(t)
	if _, err := r.RequestConflictAnalysis(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	analysisSQL(t, r, `UPDATE flow_runs SET result=json_set(result,'$.EffectState','unknown') WHERE node_id='prepare_integration'`)
	q, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "unsafe-analysis-claim"})
	if err != nil || q.Request != nil || q.Reason != "integration_wait" {
		t.Fatal(q, err)
	}
}
