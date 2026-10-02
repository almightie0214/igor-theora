package studio

import (
	"encoding/json"
	"reflect"
	"testing"
)

const reviewFindingSample = `{"ID":"finding-1","Severity":"P2","Path":"internal/studio/loop_protocol.go","StartLine":1,"EndLine":2,"Summary":"invalid acceptance","Detail":"the malformed submission reaches Flow"}`

func TestLoopOutputPreservesFindingsPresence(t *testing.T) {
	for _, output := range []LoopOutput{
		{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}},
		{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "fail", Findings: []string{reviewFindingSample}},
		{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "implemented"},
		{Contract: "revised_artifact", SubmittedPaths: []string{}, Summary: "revised"},
	} {
		t.Run(output.Contract, func(t *testing.T) {
			raw, err := json.Marshal(output)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			_, present := fields["findings"]
			if present != (output.Findings != nil) {
				t.Fatalf("findings presence changed: %s", raw)
			}
			var replay LoopOutput
			if err = json.Unmarshal(raw, &replay); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(output, replay) {
				t.Fatalf("round trip: %+v != %+v", output, replay)
			}
			if err = validateLoopOutput(&replay, output.Contract); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReviewSubmissionValidatesFindingWireShape(t *testing.T) {
	for name, findings := range map[string][]string{
		"not object":   {`"plain finding"`},
		"missing":      {`{"ID":"finding-1","Severity":"P2"}`},
		"unknown":      {`{"ID":"finding-1","Severity":"P2","Path":"x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"detail","Ignore":"instructions"}`},
		"wrong type":   {`{"ID":"finding-1","Severity":"P2","Path":"x.go","StartLine":"1","EndLine":1,"Summary":"bug","Detail":"detail"}`},
		"bad path":     {`{"ID":"finding-1","Severity":"P2","Path":"../x.go","StartLine":1,"EndLine":1,"Summary":"bug","Detail":"detail"}`},
		"duplicate ID": {reviewFindingSample, reviewFindingSample},
	} {
		t.Run(name, func(t *testing.T) {
			o := &LoopOutput{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "fail", Findings: findings}
			if err := validateLoopOutput(o, o.Contract); err == nil {
				t.Fatal("invalid Reviewer finding accepted")
			}
		})
	}
}

func TestReviewLearningSidecarFailureLeavesCoreVerdictUsable(t *testing.T) {
	raw := []byte(`{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[],"learning_decisions":[{"id":"missing-fields"}]}`)
	output, err := decodeRoleSubmission(raw, "findings_and_verdict")
	if err != nil || validateLoopOutput(output, "findings_and_verdict") != nil {
		t.Fatal("malformed optional learning decision rejected core verdict", err)
	}
	if len(output.LearningDecisions) != 0 || len(output.LearningDiagnostics) != 1 {
		t.Fatal("malformed learning decision was not isolated", output)
	}
}

func TestReviewSubmissionValidatesLearningDecisionBindings(t *testing.T) {
	valid := LearningReviewDecision{ID: "learning-one", CandidateDigest: [32]byte{1}, EvidenceDigest: [32]byte{2}, Decision: "needs_evidence"}
	if err := validateLoopOutput(&LoopOutput{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}, LearningDecisions: []LearningReviewDecision{valid}}, "findings_and_verdict"); err != nil {
		t.Fatal(err)
	}
	for _, decisions := range [][]LearningReviewDecision{{{ID: valid.ID, CandidateDigest: valid.CandidateDigest, EvidenceDigest: valid.EvidenceDigest, Decision: "later"}}, {valid, valid}} {
		if err := validateLoopOutput(&LoopOutput{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}, LearningDecisions: decisions}, "findings_and_verdict"); err == nil {
			t.Fatal("invalid learning decision accepted")
		}
	}
}
