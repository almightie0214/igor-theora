package flow

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"
)

// Parallel work uses Implement stages. Prepare/Gate/Review/Publish share the
// target reservation and cannot run concurrently just to construct a fixture.
func siblingDevelopmentFixture(t *testing.T) (Root, []SettleCommand) {
	t.Helper()
	b := siblingImplementationBundle()
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	integrationReadyBundle(t, r, b)
	var results []SettleCommand
	for _, id := range []NodeID{NodeID(DevelopmentImplement), NodeID("sibling-" + string(DevelopmentImplement))} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim-" + string(id)})
		if err != nil || claim.Request == nil || claim.Request.Node != id {
			t.Fatalf("%s: %+v %v", id, claim, err)
		}
		results = append(results, developmentStageResult(*claim.Request, DevelopmentImplement, DevelopmentSubmitted, "result-"+string(id)))
	}
	return r, results
}

func siblingImplementationBundle() GoalBundle {
	b := integrationBundle("project", "repo/main", 0)
	g := &b.Tasks[0].Graph
	g.Nodes[0].Outputs = append(g.Nodes[0].Outputs, developmentPort("workspace", "workspace_receipt"))
	g.Development.Executors = append(g.Development.Executors, DevelopmentExecutor{Stage: DevelopmentImplement, ExecutorKey: "opaque", Policy: *g.Nodes[0].Policy})
	id := NodeID(DevelopmentImplement)
	n := developmentNodeFor(*g, DevelopmentExpansionNode{ID: id, Stage: DevelopmentImplement})
	finalizeID := NodeID(DevelopmentFinalize)
	finalize := developmentNodeFor(*g, DevelopmentExpansionNode{ID: finalizeID, Stage: DevelopmentFinalize})
	g.Nodes = append(g.Nodes, n, finalize)
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: id, Stage: DevelopmentImplement, Round: 1, BranchID: "main"})
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: finalizeID, Stage: DevelopmentFinalize, Round: 1, BranchID: "main"})
	for i := range g.Nodes {
		if g.Nodes[i].ID != "seed" && g.Nodes[i].ID != id {
			g.Nodes[i].Key = NodeKey("zz-" + string(g.Nodes[i].Key))
		}
	}
	for i := range g.Edges {
		if g.Edges[i].Input == "implementation" {
			g.Edges[i].From = finalizeID
		}
	}
	for _, port := range n.Inputs {
		g.Edges = append(g.Edges, Edge{From: "seed", To: id, Kind: Consumes, Output: port.Name, Input: port.Name})
	}
	g.Edges = append(g.Edges,
		Edge{From: id, To: finalizeID, Kind: OnOutcome, Outcome: string(DevelopmentSubmitted)},
		Edge{From: id, To: finalizeID, Kind: Consumes, Output: "submission", Input: "submission"},
		Edge{From: finalizeID, To: NodeID(DevelopmentPrepare), Kind: OnOutcome, Outcome: string(DevelopmentFinalized)},
	)
	for _, original := range append([]Node{}, g.Nodes[1:]...) {
		original.ID, original.Key = NodeID("sibling-"+string(original.ID)), NodeKey("sibling-"+string(original.Key))
		g.Nodes = append(g.Nodes, original)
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
	return b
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
	n := snapshot.Nodes[NodeID("sibling-"+string(DevelopmentImplement))]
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
