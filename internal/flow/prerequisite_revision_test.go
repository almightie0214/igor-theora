package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
)

func twoPrerequisiteSources(t *testing.T) (Root, SettleCommand, SettleCommand) {
	t.Helper()
	b := prerequisiteBundle()
	g := &b.Tasks[0].Graph
	n := developmentNodeFor(*g, DevelopmentExpansionNode{ID: "B2", Stage: DevelopmentImplement})
	g.Nodes = append(g.Nodes, n)
	g.Development.Nodes = append(g.Development.Nodes, DevelopmentNodeBinding{ID: "B2", Stage: DevelopmentImplement, Round: 1, BranchID: "independent"})
	for _, p := range n.Inputs {
		g.Edges = append(g.Edges, Edge{From: "seed", To: n.ID, Kind: Consumes, Input: p.Name, Output: p.Name})
	}
	g.Edges = append(g.Edges, Edge{From: n.ID, To: NodeID(DevelopmentPublish), Kind: RequiresSuccess})
	r, first := prerequisiteBlockedBundle(t, b)
	ctx := context.Background()
	q, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "B2"})
	if err != nil || q.Request == nil || q.Request.Node != "B2" {
		t.Fatal(q, err)
	}
	second := first
	second.RunID, second.Epoch, second.ClaimToken = q.Request.RunID, q.Request.Epoch, q.Request.ClaimToken
	second.CommandID, second.ResultID = "B2-result", "B2-result"
	for _, c := range []SettleCommand{first, second} {
		if _, err = r.Settle(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	return r, first, second
}

func registerRevisionAnalysis(t *testing.T, r Root, c SettleCommand, id string) PrerequisiteReceipt {
	t.Helper()
	receipt, err := r.RequestPrerequisiteAnalysis(context.Background(), PrerequisiteRequest{Project: c.Project, Source: c.RunID, CommandID: id})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestPrerequisiteRedesignAfterIndependentOwnerGraphAdvance(t *testing.T) {
	r, first, second := twoPrerequisiteSources(t)
	ctx := context.Background()
	b := prerequisiteBundle()
	original := registerRevisionAnalysis(t, r, first, "analysis-B1")
	q, err := r.Claim(ctx, ClaimCommand{Project: first.Project, Goal: b.ID, CommandID: "first-design"})
	if err != nil || q.Request == nil || q.Request.Node != original.Node {
		t.Fatal(q, err)
	}
	rejected := successResult(*q.Request)
	rejected.CommandID, rejected.ResultID = "rejected-design", "rejected-design"
	rejected.Class, rejected.Reason, rejected.Outputs = "parked", "invalid_prerequisite_proposal", nil
	rejected.Checkpoint = []byte("unaccepted draft")
	if _, err = r.Settle(ctx, rejected); err != nil {
		t.Fatal(err)
	}
	other := registerRevisionAnalysis(t, r, second, "analysis-B2")
	if other.Revision.Revision <= original.Revision.Revision {
		t.Fatal("owner did not advance graph")
	}
	if _, err = r.RedesignPrerequisite(ctx, RedesignPrerequisiteCommand{Project: first.Project, Source: first.RunID, ExpectedRun: rejected.RunID, CommandID: "redesign-B1"}); err != nil {
		t.Fatal(err)
	}
	command := acceptBothRevisionAnalyses(t, r, first, second, original)
	items, err := r.QueryPrerequisites(ctx, first.Project)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Source.Run == first.RunID {
			if item.Analysis.Revision != original.Revision || item.AcceptedRevision != command.Design.ExpectedRevision || item.AcceptedRevision.Revision != other.Revision.Revision {
				t.Fatal("registration/admission conflated", item)
			}
		}
	}
	applied, err := r.ApplyPrerequisite(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReleasePrerequisite(ctx, PrerequisiteRequest{Project: first.Project, Source: first.RunID, CommandID: "release"}); err != nil {
		t.Fatal(err)
	}
	assertPrerequisiteContinuation(t, r, first, applied)
}

func acceptBothRevisionAnalyses(t *testing.T, r Root, first, second SettleCommand, original PrerequisiteReceipt) PrerequisiteCommand {
	t.Helper()
	b := prerequisiteBundle()
	var chosen PrerequisiteCommand
	for _, id := range []string{"analysis-next-1", "analysis-next-2"} {
		q, err := r.Claim(context.Background(), ClaimCommand{Project: first.Project, Goal: b.ID, CommandID: id})
		if err != nil || q.Request == nil {
			t.Fatal(q, err)
		}
		source, before := second.RunID, NodeID("B2")
		if q.Request.Node == original.Node {
			source, before = first.RunID, "B"
		}
		d := PrerequisiteDesign{Source: source, ExpectedRevision: q.Request.ExecutionGraph, After: "seed", Before: before, Reason: "same task", Work: "derive value", Result: "value", Role: "implementer", Input: "specification", Output: "implementation"}
		raw := canonicalJSON(struct {
			Prerequisite PrerequisiteDesign `json:"prerequisite"`
		}{d})
		c := successResult(*q.Request)
		c.CommandID, c.ResultID = id+"-result", id+"-result"
		c.Outcome = "analyzed"
		c.Outputs = []ArtifactOutput{{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
		receipt, err := r.Settle(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		if source == first.RunID {
			chosen = PrerequisiteCommand{Project: first.Project, Source: source, CommandID: "apply", AnalysisRun: q.Request.RunID, ProposalArtifact: receipt.Artifacts["repair_proposal"].ID, ProposalDigest: sha256.Sum256(raw), Design: d}
		}
	}
	if chosen.Source == "" {
		t.Fatal("redesigned B1 not admitted")
	}
	return chosen
}

func TestPrerequisiteSealedDesignDoesNotRebaseAfterOwnerAdvance(t *testing.T) {
	r, first, second := twoPrerequisiteSources(t)
	command := acceptPrerequisiteDesign(t, r, first)
	registerRevisionAnalysis(t, r, second, "analysis-B2")
	if _, err := r.ApplyPrerequisite(context.Background(), command); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal("sealed command silently rebased", err)
	}
}
