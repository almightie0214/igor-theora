package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func TestDevelopmentPublishRejectsConsumesOnlyTopology(t *testing.T) {
	b := developmentSettlementBundle()
	g := &b.Tasks[0].Graph
	for i, e := range g.Edges {
		if e.Kind == OnOutcome && e.From == NodeID(DevelopmentReview) && e.To == NodeID(DevelopmentPublish) {
			g.Edges = append(g.Edges[:i], g.Edges[i+1:]...)
			break
		}
	} // Keep the Artifact binding.
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "invalid-topology", Bundle: b}); !errors.Is(err, ErrDevelopmentExpansion) {
		t.Fatalf("Consumes-only topology accepted: %v", err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_graphs").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid graph persisted: %d %v", count, err)
	}
	// The normal control topology remains publishable, claimable and settleable.
	r, c := developmentSettlementFixture(t)
	if _, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c)); err != nil {
		t.Fatal(err)
	}
}

func developmentIndirectBranchBundle(incoming bool) GoalBundle {
	b := developmentSettlementBundle()
	g := &b.Tasks[0].Graph
	g.Nodes, g.Edges, g.Development.Nodes = g.Nodes[:1], nil, nil
	stages := []DevelopmentExpansionNode{
		{ID: NodeID(DevelopmentPrepare), Stage: DevelopmentPrepare, Round: 1, BranchID: "main"},
		{ID: "prepare-b", Stage: DevelopmentPrepare, Round: 1, BranchID: "other"},
		{ID: NodeID(DevelopmentReview), Stage: DevelopmentGate, Round: 1, BranchID: "main"},
		{ID: "review-a", Stage: DevelopmentReview, Round: 1, BranchID: "main"},
		{ID: NodeID(DevelopmentPublish), Stage: DevelopmentPublish, Round: 1, BranchID: "main"},
		{ID: "gate-b", Stage: DevelopmentGate, Round: 1, BranchID: "other"},
		{ID: "review-b", Stage: DevelopmentReview, Round: 1, BranchID: "other"},
		{ID: "publish-b", Stage: DevelopmentPublish, Round: 1, BranchID: "other"},
	}
	for _, stage := range stages {
		n := developmentNodeFor(*g, stage)
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: n.ID, Stage: stage.Stage, Round: 1, BranchID: stage.BranchID})
		for _, port := range n.Inputs {
			from := NodeID("seed")
			if port.Name == "preparation" {
				from = NodeID(DevelopmentPrepare)
				if stage.BranchID == "other" {
					from = "prepare-b"
				}
			}
			if port.Name == "gate" {
				from = NodeID(DevelopmentReview)
				if stage.BranchID == "other" {
					from = "gate-b"
				}
			}
			if port.Name == "review" {
				from = "review-a"
				if stage.BranchID == "other" {
					from = "review-b"
				}
			}
			g.Edges = append(g.Edges, Edge{From: from, To: n.ID, Kind: Consumes, Input: port.Name, Output: port.Name})
		}
	}
	ordinary := g.Nodes[0]
	ordinary.ID, ordinary.Key, ordinary.Outputs = "ordinary", "ordinary", nil
	g.Nodes = append(g.Nodes, ordinary)
	g.Edges = append(g.Edges,
		Edge{From: NodeID(DevelopmentPrepare), To: NodeID(DevelopmentReview), Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		Edge{From: "prepare-b", To: "gate-b", Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		Edge{From: "ordinary", To: "prepare-b", Kind: RequiresSuccess},
		Edge{From: NodeID(DevelopmentReview), To: "review-a", Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		Edge{From: "review-a", To: NodeID(DevelopmentPublish), Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
		Edge{From: "gate-b", To: "review-b", Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		Edge{From: "review-b", To: "publish-b", Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
		Edge{From: "ordinary", To: "gate-b", Kind: RequiresSuccess},
	)
	if incoming {
		g.Edges = append(g.Edges, Edge{From: NodeID(DevelopmentReview), To: "ordinary", Kind: RequiresSuccess}, Edge{From: "ordinary", To: "review-a", Kind: RequiresSuccess})
	} else {
		g.Edges = append(g.Edges, Edge{From: "review-a", To: "ordinary", Kind: RequiresSuccess})
	}
	g.CompletionNodes = []NodeID{NodeID(DevelopmentPublish), "publish-b"}
	return b
}

func TestDevelopmentSettlementRejectsIndirectControlReplacement(t *testing.T) {
	for _, incoming := range []bool{false, true} {
		name := "outgoing"
		if incoming {
			name = "incoming"
		}
		t.Run(name, func(t *testing.T) {
			b := developmentIndirectBranchBundle(incoming)
			r, source := startDevelopmentSettlement(t, b)
			source.Outcome = string(DevelopmentGateViolation)
			port := developmentPort("gate", "gate_report")
			payload := reviewFixtureGatePayload("hard_violation")
			source.Outputs = []ArtifactOutput{{Port: port.Name, Type: port.Type, Payload: payload, Digest: sha256.Sum256(payload)}}
			triage, assignment := prepareCorrectionAssignment(t, r, source)
			a := developmentApplication(t, r, assignment)
			before := developmentCounts(t, r)
			ids := []NodeID{NodeID(DevelopmentReview), triage.Expansion.Triage, "review-a", "ordinary", "gate-b", "review-b", "publish-b"}
			states := make(map[NodeID]string, len(ids))
			for _, id := range ids {
				var state string
				if err := r.store.db.QueryRow("SELECT state FROM flow_nodes WHERE id=? AND graph_revision=?", id, triage.Expansion.NextRevision).Scan(&state); err != nil {
					t.Fatal(err)
				}
				states[id] = state
			}
			_, err := r.SettleDevelopment(t.Context(), assignment, a)
			if !errors.Is(err, ErrDevelopmentExpansion) {
				t.Errorf("unsafe replacement accepted: %v", err)
			}
			if after := developmentCounts(t, r); !reflect.DeepEqual(before, after) {
				t.Errorf("partial acceptance: %v -> %v", before, after)
			}
			for id, want := range states {
				var state string
				if err := r.store.db.QueryRow("SELECT state FROM flow_nodes WHERE id=? AND graph_revision=?", id, triage.Expansion.NextRevision).Scan(&state); err != nil || state != want {
					t.Errorf("%s: %s, want %s: %v", id, state, want, err)
				}
			}
		})
	}
}
