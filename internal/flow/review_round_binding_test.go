package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// A repaired implementation must cross Prepare/Gate again. Even a previously
// valid pass cannot authorize the new fixed candidate, including after reopen.
func TestReviewFixRoundRejectsPreviousCandidatePass(t *testing.T) {
	b := developmentSettlementBundle()
	downstream := validBundle().Tasks[0]
	downstream.ID, downstream.Key = "downstream", "downstream"
	downstream.Workflow.WorkflowRun = "downstream-graph"
	b.Tasks = append(b.Tasks, downstream)
	b.Edges = []TaskEdge{{From: b.Tasks[0].ID, To: downstream.ID, Kind: RequiresSuccess}}
	r, previous := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	settleCorrectionAssignment(t, r, previous)
	binding := reviewFixtureBinding()
	binding.Candidate.Digest = sha256.Sum256([]byte("fixed candidate"))
	binding.Commit, binding.Tree = binding.Tree, binding.Commit
	binding.Gate.Digest = sha256.Sum256([]byte("fresh gate"))
	implementation := settleFreshReviewInputs(t, r, b, binding)
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-review"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	if q.Inputs["implementation"] != implementation {
		t.Fatal("Review did not consume repaired implementation")
	}
	c := developmentStageResult(q, DevelopmentReview, DevelopmentReviewPassed, "fresh-verdict")
	// Check immutable fixed inputs before recording this execution's actual native result.
	if err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		snapshot, _, err := loadClaimSnapshot(t.Context(), tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
		if err != nil {
			return err
		}
		return validateDevelopmentReview(t.Context(), tx, snapshot.Bundle, q, c)
	}); err == nil {
		t.Fatal("previous round verdict accepted")
	}
	var verdict ReviewVerdict
	if err := json.Unmarshal(c.Outputs[0].Payload, &verdict); err != nil {
		t.Fatal(err)
	}
	verdict.Binding = binding
	c.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
	setRoundPayload(t, &c, verdict)
	bindPassingReviewFixture(t, r, &c)
	app := developmentApplication(t, r, c)
	accepted, err := r.SettleDevelopment(ctx, c, app)
	if err != nil || accepted.Expansion.ParkReason != "integration_readiness_required" {
		t.Fatal(accepted, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	c.CommandID = "replay-fresh-verdict"
	replayed, err := r.SettleDevelopment(ctx, c, app)
	if err != nil || !reflect.DeepEqual(accepted, replayed) {
		t.Fatal("fresh verdict replay", replayed, err)
	}
	assertReviewedPublishIsReady(t, r, b)
}

func settleFreshReviewInputs(t *testing.T, r Root, b GoalBundle, binding ReviewBinding) ArtifactBinding {
	t.Helper()
	ctx := context.Background()
	var implementation, preparation ArtifactBinding
	for i, stage := range []DevelopmentStage{DevelopmentFix, DevelopmentFinalize, DevelopmentPrepare, DevelopmentGate} {
		claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-" + string(stage)})
		if err != nil || claim.Request == nil {
			t.Fatal(claim, err)
		}
		q := *claim.Request
		outcomes := []DevelopmentOutcome{DevelopmentSubmitted, DevelopmentFinalized, DevelopmentClean, DevelopmentGatePassed}
		c := developmentStageResult(q, stage, outcomes[i], "result-"+string(stage))
		c.Completion = &CompletionEvidence{Commit: binding.Commit, Tree: binding.Tree, Evidence: []string{binding.Candidate.Object}}
		if stage == DevelopmentFix {
			bindWorkflowFixEvidence(t, r, q, &c)
		}
		switch stage {
		case DevelopmentFinalize:
			c.Outputs[0].Payload = []byte("repaired implementation")
			c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
		case DevelopmentPrepare:
			if q.Inputs["implementation"] != implementation {
				t.Fatal("Prepare reused old implementation")
			}
			setRoundPayload(t, &c, struct{ Candidate ReviewCandidateReference }{binding.Candidate})
		case DevelopmentGate:
			if q.Inputs["preparation"] != preparation {
				t.Fatal("Gate reused old preparation")
			}
			setRoundPayload(t, &c, ReviewGateEvidence{Binding: binding, Outcome: "pass"})
		}
		receipt, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c))
		if err != nil {
			t.Fatal(stage, err)
		}
		if stage == DevelopmentFinalize {
			implementation = receipt.Artifacts["implementation"]
		}
		if stage == DevelopmentPrepare {
			preparation = receipt.Artifacts["preparation"]
		}
	}
	return implementation
}

func setRoundPayload(t *testing.T, c *SettleCommand, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
}

func assertReviewedPublishIsReady(t *testing.T, r Root, b GoalBundle) {
	t.Helper()
	ctx := context.Background()
	if err := r.Initialize(ctx, RuntimePolicy{LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	next, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fresh-publish"})
	if err != nil || next.Request == nil || next.Request.Integration == nil {
		t.Fatal("review did not open reserved Publish", next, err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE id='downstream'").Scan(&state); err != nil || state != "pending" {
		t.Fatal("downstream completed before publication", state, err)
	}
}
