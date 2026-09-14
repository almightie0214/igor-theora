package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCorrectionDispositionCoverage(t *testing.T) {
	review := json.RawMessage(`{"Findings":[{"ID":"a"},{"ID":"b"}]}`)
	valid := []FindingDisposition{{Finding: "a", Status: "applied", Evidence: "test now passes"}, {Finding: "b", Status: "rejected", Evidence: "source proves the claimed path is unreachable"}}
	if err := validateFindingDispositions(review, valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]FindingDisposition{valid[:1], {valid[0], valid[0]}, {{Finding: "other", Status: "applied", Evidence: "x"}, valid[1]}, {{Finding: "a", Status: "unresolved", Evidence: "needs further work"}, valid[1]}, {{Finding: "a", Status: "applied"}, valid[1]}} {
		if err := validateFindingDispositions(review, bad); err == nil {
			t.Fatal("accepted missing/unresolved verification", bad)
		}
	}
}

func TestCorrectionSubmissionAndDurableReviewerEvidence(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	m, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	turn := InvocationTurn{Output: &LoopOutput{Contract: "implementation_result", Summary: "done", Reference: "source"}}
	if err = s.verifyCorrectionSubmission(ctx, m.Admission.Lane, m.ID, "response", &turn); err != nil {
		t.Fatal(err)
	}
	if turn.Output != nil || len(turn.Content) != 1 || turn.Content[0].Role != "user" {
		t.Fatal("missing dispositions completed the work")
	}
	output := &LoopOutput{Contract: "implementation_result", Summary: "verified", Reference: "source", Dispositions: []FindingDisposition{{Finding: "f", Status: "rejected", Evidence: "exact source and test contradict the finding"}}}
	turn = InvocationTurn{Output: output}
	if err = s.verifyCorrectionSubmission(ctx, m.Admission.Lane, m.ID, "response-valid", &turn); err != nil || turn.Output == nil {
		t.Fatal(err)
	}
}

func TestCorrectionEvidenceIsDurableForReviewer(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	ctx := context.Background()
	m, err := s.AdmitFix(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	output := &LoopOutput{Contract: "implementation_result", Summary: "verified", Reference: "source", Dispositions: []FindingDisposition{{Finding: "f", Status: "rejected", Evidence: "exact source and test contradict the finding"}}}
	r, _, err := s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.ManifestDigest, r.Outcome, r.Output = m.ID, m.Digest, "completed", output
	if err = s.saveLoop(ctx, &r); err != nil {
		t.Fatal(err)
	}
	a, err := fixAssignment(c.Request)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := s.correctionEvidence(ctx, m, a)
	if err != nil || evidence.SourceReview != a.Lineage.SourceRun || evidence.AssignmentDigest != m.Admission.Fix.AssignmentDigest {
		t.Fatal(evidence, err)
	}
	raw, err := reviewerContext(&ReviewerPacket{Implementation: ImplementationArtifact{Corrections: evidence}})
	if err != nil || !strings.Contains(string(raw), output.Dispositions[0].Evidence) {
		t.Fatal("next Reviewer lost disposition evidence", err)
	}
}
