package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

func reviewFixtureBinding() ReviewBinding {
	return ReviewBinding{
		Candidate: ReviewCandidateReference{Object: "candidate.json", Digest: sha256.Sum256([]byte("candidate"))},
		Head:      strings.Repeat("a", 40), Commit: strings.Repeat("b", 40), Tree: strings.Repeat("c", 40),
		Gate: ReviewGateReference{Path: "gate.json", Digest: sha256.Sum256([]byte("gate"))},
	}
}

func reviewFixturePayload(port string) []byte {
	binding := reviewFixtureBinding()
	var value any
	switch port {
	case "preparation":
		value = struct{ Candidate ReviewCandidateReference }{binding.Candidate}
	case "gate":
		value = ReviewGateEvidence{Binding: binding, Outcome: "pass"}
	default:
		return []byte(port)
	}
	raw, _ := json.Marshal(value)
	return raw
}

func reviewFixtureGatePayload(outcome string) []byte {
	raw, _ := json.Marshal(ReviewGateEvidence{Binding: reviewFixtureBinding(), Outcome: outcome})
	return raw
}

func setReviewFixtureVerdict(c *SettleCommand) {
	verdict := ReviewVerdict{Binding: reviewFixtureBinding(), Verdict: DevelopmentOutcome(c.Outcome), Findings: []ReviewFinding{}}
	c.Completion = &CompletionEvidence{Commit: verdict.Binding.Commit, Tree: verdict.Binding.Tree, Evidence: []string{verdict.Binding.Candidate.Object}}
	if c.Outcome == "changes_requested" {
		verdict.Findings = []ReviewFinding{{ID: "finding-1", Severity: "P1", Path: "internal/flow/review.go", StartLine: 1, EndLine: 2, Summary: "Validate exact binding", Detail: "Reject another candidate before storing success"}}
	}
	c.Outputs[0].Payload, _ = json.Marshal(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
}

// Read the existing claim to bind a pass; never install lifecycle projections.
func bindPassingReviewFixture(t *testing.T, r Root, c *SettleCommand) {
	t.Helper()
	c.ReviewIntegration = nil
	if c.Outcome != string(DevelopmentReviewPassed) {
		return
	}
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		q, _, err := r.store.settlementRun(context.Background(), tx, *c)
		if err != nil {
			return err
		}
		snapshot, _, err := loadClaimSnapshot(context.Background(), tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
		if err != nil {
			return err
		}
		entry, allowed, err := integrationClaimEntry(context.Background(), tx, lineageTask(snapshot.Bundle, q.Task), q.Project, q.WorkUnit)
		if err != nil {
			return err
		}
		if !allowed || entry == nil {
			return ErrInvalidResult
		}
		q.Integration = entry
		var verdict ReviewVerdict
		if err := json.Unmarshal(c.Outputs[0].Payload, &verdict); err != nil {
			return err
		}
		c.ReviewIntegration = reviewIntegrationFixture(q, verdict.Binding)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readReviewClaimForFixture(t *testing.T, r Root, c SettleCommand) ExecutionRequest {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Request.RunID')=? ORDER BY sequence DESC LIMIT 1`, c.Project, c.RunID, c.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var receipt ClaimReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Request == nil {
		t.Fatal("exact review claim missing", err)
	}
	return *receipt.Request
}
