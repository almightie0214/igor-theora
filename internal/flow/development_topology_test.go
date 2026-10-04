package flow

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestDevelopmentPublishRejectsConsumesOnlyTopology(t *testing.T) {
	b := developmentSettlementBundle()
	g := &b.Tasks[0].Workflow
	for i, e := range g.Requirements {
		if e.Kind == OnOutcome && e.From == WorkID(DevelopmentReview) && e.To == WorkID(DevelopmentPublish) {
			g.Requirements = append(g.Requirements[:i], g.Requirements[i+1:]...)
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
	g := &b.Tasks[0].Workflow
	g.Units, g.Requirements, g.Development.Units = g.Units[:1], nil, nil
	stages := []DevelopmentExpansionWork{
		{ID: WorkID(DevelopmentPrepare), Stage: DevelopmentPrepare, Round: 1, BranchID: "main"},
		{ID: "prepare-b", Stage: DevelopmentPrepare, Round: 1, BranchID: "other"},
		{ID: WorkID(DevelopmentReview), Stage: DevelopmentGate, Round: 1, BranchID: "main"},
		{ID: "review-a", Stage: DevelopmentReview, Round: 1, BranchID: "main"},
		{ID: WorkID(DevelopmentPublish), Stage: DevelopmentPublish, Round: 1, BranchID: "main"},
		{ID: "gate-b", Stage: DevelopmentGate, Round: 1, BranchID: "other"},
		{ID: "review-b", Stage: DevelopmentReview, Round: 1, BranchID: "other"},
		{ID: "publish-b", Stage: DevelopmentPublish, Round: 1, BranchID: "other"},
	}
	for _, stage := range stages {
		n := developmentNodeFor(*g, stage)
		g.Units = append(g.Units, n)
		g.Development.Units = append(g.Development.Units, DevelopmentWorkBinding{ID: n.ID, Stage: stage.Stage, Round: 1, BranchID: stage.BranchID})
		for _, port := range n.Inputs {
			from := WorkID("seed")
			if port.Name == "preparation" {
				from = WorkID(DevelopmentPrepare)
				if stage.BranchID == "other" {
					from = "prepare-b"
				}
			}
			if port.Name == "gate" {
				from = WorkID(DevelopmentReview)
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
			g.Requirements = append(g.Requirements, WorkDependency{From: from, To: n.ID, Kind: Consumes, Input: port.Name, Output: port.Name})
		}
	}
	ordinary := g.Units[0]
	ordinary.ID, ordinary.Key, ordinary.Outputs = "ordinary", "ordinary", nil
	g.Units = append(g.Units, ordinary)
	g.Requirements = append(g.Requirements,
		WorkDependency{From: WorkID(DevelopmentPrepare), To: WorkID(DevelopmentReview), Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		WorkDependency{From: "prepare-b", To: "gate-b", Kind: OnOutcome, Outcome: string(DevelopmentClean)},
		WorkDependency{From: "ordinary", To: "prepare-b", Kind: RequiresSuccess},
		WorkDependency{From: WorkID(DevelopmentReview), To: "review-a", Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		WorkDependency{From: "review-a", To: WorkID(DevelopmentPublish), Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
		WorkDependency{From: "gate-b", To: "review-b", Kind: OnOutcome, Outcome: string(DevelopmentGatePassed)},
		WorkDependency{From: "review-b", To: "publish-b", Kind: OnOutcome, Outcome: string(DevelopmentReviewPassed)},
		WorkDependency{From: "ordinary", To: "gate-b", Kind: RequiresSuccess},
	)
	if incoming {
		g.Requirements = append(g.Requirements, WorkDependency{From: WorkID(DevelopmentReview), To: "ordinary", Kind: RequiresSuccess}, WorkDependency{From: "ordinary", To: "review-a", Kind: RequiresSuccess})
	} else {
		g.Requirements = append(g.Requirements, WorkDependency{From: "review-a", To: "ordinary", Kind: RequiresSuccess})
	}
	g.Required = []WorkID{WorkID(DevelopmentPublish), "publish-b"}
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
			ids := []WorkID{WorkID(DevelopmentReview), triage.Expansion.Triage, "review-a", "ordinary", "gate-b", "review-b", "publish-b"}
			states := make(map[WorkID]string, len(ids))
			for _, id := range ids {
				if id != triage.Expansion.Triage {
					id = currentFixtureWork(t, r, ExecutionRequest{Project: source.Project, Goal: "goal-id", Task: "task-id"}, id)
				}
				var state string
				if err := r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE id=? AND workflow_id=?", id, triage.Expansion.WorkflowRun).Scan(&state); err != nil {
					t.Fatal(err)
				}
				states[id] = state
			}
			_, err := r.SettleDevelopment(t.Context(), assignment, a)
			if !errors.Is(err, ErrDevelopmentExpansion) {
				t.Errorf("unsafe replacement accepted: %v", err)
			}
			assertDevelopmentObservationDelta(t, r, assignment, before)
			for id, want := range states {
				var state string
				if err := r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE id=? AND workflow_id=?", id, triage.Expansion.WorkflowRun).Scan(&state); err != nil || state != want {
					t.Errorf("%s: %s, want %s: %v", id, state, want, err)
				}
			}
		})
	}
}
