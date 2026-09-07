package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func siblingDevelopmentFixture(t *testing.T) (Root, []SettleCommand) {
	t.Helper()
	b := developmentSettlementBundle()
	g := &b.Tasks[0].Graph
	for _, original := range append([]Node{}, g.Nodes[1:]...) {
		n := original
		n.ID, n.Key = NodeID("sibling-"+string(n.ID)), NodeKey("sibling-"+string(n.Key))
		g.Nodes = append(g.Nodes, n)
	}
	for _, original := range append([]DevelopmentNodeBinding{}, g.Development.Nodes...) {
		original.ID = NodeID("sibling-" + string(original.ID))
		original.BranchID = "sibling"
		g.Development.Nodes = append(g.Development.Nodes, original)
	}
	for _, e := range append([]Edge{}, g.Edges...) {
		e.To = NodeID("sibling-" + string(e.To))
		if e.From != "seed" {
			e.From = NodeID("sibling-" + string(e.From))
		}
		g.Edges = append(g.Edges, e)
	}
	g.CompletionNodes = append(g.CompletionNodes, NodeID("sibling-"+string(DevelopmentPublish)))
	r, first := startDevelopmentSettlement(t, b)
	r.store.runtime.policy.Capacity = 2
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "sibling-claim"})
	if err != nil || claim.Request == nil {
		t.Fatalf("sibling: %+v %v", claim, err)
	}
	second := first
	second.RunID, second.ClaimToken = claim.Request.RunID, claim.Request.ClaimToken
	second.CommandID, second.ResultID = "sibling-result", "sibling-result"
	return r, []SettleCommand{first, second}
}

func TestDevelopmentSiblingStalePlanRebasesWithoutNewRun(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	apps := []DevelopmentExpansionApplication{developmentApplication(t, r, results[0]), developmentApplication(t, r, results[1])}
	first, err := r.SettleDevelopment(ctx, results[0], apps[0])
	if err != nil {
		t.Fatal(err)
	}
	assertSiblingActiveProjection(t, r, results[1])
	second, err := r.SettleDevelopment(ctx, results[1], apps[1])
	if err != nil {
		t.Fatal(err)
	}
	if second.Expansion.Identity != apps[1].Plan.Identity || second.Expansion.ExpectedRevision.Revision != 2 || second.Expansion.NextRevision != 3 {
		t.Fatalf("rebase: %+v", second.Expansion)
	}
	b, err := r.QueryBundle(ctx, results[0].Project, "goal-id", 0)
	if err != nil || b.Graph.Revision != 3 || len(b.Tasks[0].Graph.CompletionNodes) != 2 {
		t.Fatalf("bundle: %+v %v", b, err)
	}
	assertSiblingHistoryAndReplay(t, r, results, apps, []SettleReceipt{first, second})
}

func assertSiblingActiveProjection(t *testing.T, r Root, c SettleCommand) {
	t.Helper()
	var snapshot DecisionSnapshot
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		var err error
		snapshot, _, err = loadClaimSnapshot(context.Background(), tx, ClaimCommand{Project: c.Project, Goal: "goal-id"}, 2)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	n := snapshot.Nodes[NodeID("sibling-"+string(DevelopmentReview))]
	if n.ActiveRun != c.RunID || !n.HasHistory || n.State != NodeRunning {
		t.Fatalf("lost in-flight projection: %+v", n)
	}
}

func assertSiblingHistoryAndReplay(t *testing.T, r Root, results []SettleCommand, apps []DevelopmentExpansionApplication, receipts []SettleReceipt) {
	t.Helper()
	for i, c := range results {
		var revision, count int
		var state string
		if err := r.store.db.QueryRow("SELECT graph_revision,state FROM flow_runs WHERE id=?", c.RunID).Scan(&revision, &state); err != nil || revision != 1 || state != "succeeded" {
			t.Fatalf("fixed history: %d %s %v", revision, state, err)
		}
		if err := r.store.db.QueryRow("SELECT count(*) FROM flow_runs WHERE node_id=(SELECT node_id FROM flow_runs WHERE id=?)", c.RunID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("rerun: %d %v", count, err)
		}
		replay, err := r.SettleDevelopment(context.Background(), c, apps[i])
		if err != nil || !reflect.DeepEqual(receipts[i], replay) {
			t.Fatalf("replay: %+v %v", replay, err)
		}
	}
}
