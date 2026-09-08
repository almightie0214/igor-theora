package flow

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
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
	verdict := ReviewVerdict{Version: 1, Binding: reviewFixtureBinding(), Verdict: DevelopmentOutcome(c.Outcome), Findings: []ReviewFinding{}}
	if c.Outcome == "changes_requested" {
		verdict.Findings = []ReviewFinding{{ID: "finding-1", Severity: "P1", Path: "internal/flow/review.go", StartLine: 1, EndLine: 2, Summary: "Validate exact binding", Detail: "Reject another candidate before storing success"}}
	}
	c.Outputs[0].Payload, _ = json.Marshal(verdict)
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
}
