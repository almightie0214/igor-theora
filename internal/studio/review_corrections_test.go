package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	output := &LoopOutput{Contract: "implementation_result", Summary: "done", Reference: "source"}
	if err = s.validateCorrectionSubmission(ctx, m.Admission.Lane, m.ID, output); submissionValidation(err).Code != SubmissionCodeFindingCoverage {
		t.Fatal("missing dispositions completed the work")
	}
	output = &LoopOutput{Contract: "implementation_result", Summary: "verified", Reference: "source", Dispositions: []FindingDisposition{{Finding: "f", Status: "rejected", Evidence: "exact source and test contradict the finding"}}}
	if err = s.validateCorrectionSubmission(ctx, m.Admission.Lane, m.ID, output); err != nil {
		t.Fatal(err)
	}
	output = &LoopOutput{Contract: "implementation_result", Summary: "finding remains unresolved", Stop: workStopFixture()}
	if err = s.validateCorrectionSubmission(ctx, m.Admission.Lane, m.ID, output); err != nil || len(output.Dispositions) != 0 {
		t.Fatal("unresolved finding was forced into a disposition", err)
	}
}

func TestFindingCoverageRejectionIsDurable(t *testing.T) {
	s, c, _, _ := fixFixture(t, "original_implementer_resume")
	m, err := s.AdmitFix(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	dispatch := "finding-coverage-response"
	original := []byte(`{"response":"preserved"}`)
	if _, err = s.db.Exec(`INSERT INTO studio_http_intents(dispatch,owner,selection,evidence) VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, dispatch, m.ID, "finding-selection", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_http_responses(call_id,dispatch,record_id,sequence,kind,evidence,digest) VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,'response',0,'response',?,?)`, dispatch, original, responseDigest(original)); err != nil {
		t.Fatal(err)
	}
	output := &LoopOutput{Contract: "implementation_result", Summary: "done", Reference: "source", Dispositions: []FindingDisposition{{Finding: "f", Status: "unresolved", Evidence: "work remains"}}}
	turn, err := s.consumePlannedTurn(t.Context(), m.Admission.Lane, m.ID, dispatch, "invocation", nativeTurnInspection{Output: output, Contract: output.Contract}, nil, InvocationTurn{Content: []InvocationContent{{ID: "original", Kind: "text", Role: "assistant", Text: "original final"}}})
	if err != nil || turn.Output != nil || len(turn.Content) != 2 || !strings.Contains(turn.Content[1].Text, SubmissionCodeFindingCoverage) {
		t.Fatal(turn, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='submission_processing'`, dispatch).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result SubmissionProcessingResult
	if json.Unmarshal(raw, &result) != nil || result.Code != SubmissionCodeFindingCoverage || result.ResponseDigest != fmt.Sprintf("%x", sha256.Sum256(original)) {
		t.Fatal(string(raw))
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
	raw, err := json.Marshal(&ReviewerPacket{Implementation: ImplementationArtifact{Corrections: evidence}})
	if err != nil || !strings.Contains(string(raw), output.Dispositions[0].Evidence) {
		t.Fatal("next Reviewer lost disposition evidence", err)
	}
}

func TestGateCorrectionHasNoReviewFindingDisposition(t *testing.T) {
	s, c, _, _ := gateFixFixture(t)
	m, err := s.AdmitFix(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	output := &LoopOutput{Contract: "implementation_result", Summary: "fixed", Reference: "source", Dispositions: []FindingDisposition{{Finding: "f", Status: "applied", Evidence: "fixed"}}}
	if err = s.validateCorrectionSubmission(t.Context(), m.Admission.Lane, m.ID, output); submissionValidation(err).Code != SubmissionCodeFindingCoverage {
		t.Fatal("Gate correction accepted Review dispositions", err)
	}
	output.Dispositions = nil
	if err = s.validateCorrectionSubmission(t.Context(), m.Admission.Lane, m.ID, output); err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome, result.Output = m.ID, m.Digest, "completed", output
	if err = s.saveLoop(t.Context(), &result); err != nil {
		t.Fatal(err)
	}
	assignment, err := fixAssignment(c.Request)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := s.correctionEvidence(t.Context(), m, assignment)
	if err != nil || evidence != nil {
		t.Fatal("Gate correction produced Review evidence", evidence, err)
	}
}
