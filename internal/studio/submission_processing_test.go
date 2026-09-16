package studio

import (
	"encoding/json"
	"testing"
)

func TestWorkStopUsesEveryRoleContract(t *testing.T) {
	for _, contract := range []string{"implementation_result", "revised_artifact", "findings_and_verdict", "repair_proposal"} {
		t.Run(contract, func(t *testing.T) {
			output := &LoopOutput{Contract: contract, Summary: "partial work retained", Stop: workStopFixture()}
			if err := validateLoopOutput(output, contract); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(output)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := decodeRoleSubmission(raw, contract)
			if err != nil || validateLoopOutput(decoded, contract) != nil || decoded.Stop == nil {
				t.Fatal(string(raw), err)
			}
			request, events := invocationFixture(), invocationEvents()
			request.OutputContract = contract
			events[1].Content = &InvocationContent{ID: "final", Kind: "text", Role: "assistant", Text: string(raw)}
			events[2].Terminal.Reason = "completed"
			inspection, err := inspectNativeTurn(request, events)
			if err != nil || inspection.Output == nil || inspection.Output.Stop == nil || inspection.Submission != nil {
				t.Fatal("formal Role turn rejected stop", inspection, err)
			}
		})
	}
}

func TestWorkStopRejectsSuccessClaimsAndInvalidPrerequisiteRole(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", Summary: "partial", Reference: "fake", Stop: workStopFixture()}
	if validateLoopOutput(output, output.Contract) == nil {
		t.Fatal("stop mixed with success")
	}
	output.Reference = ""
	output.Contract = "findings_and_verdict"
	output.Stop.MissingPrerequisite = &MissingPrerequisiteReport{Reason: "missing", Resume: "continue"}
	if validateLoopOutput(output, output.Contract) == nil {
		t.Fatal("reviewer claimed implementation prerequisite")
	}
}

func TestSubmissionDecodeReportsFieldPath(t *testing.T) {
	_, err := decodeRoleSubmission([]byte(`{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[],"extra":true}`), "findings_and_verdict")
	validation := submissionValidation(err)
	if validation.Code != SubmissionCodeInvalid || len(validation.Issues) != 1 || validation.Issues[0].Path != "$.extra" {
		t.Fatal(validation)
	}
}

func TestSubmissionDecodeRejectsInvalidWireShape(t *testing.T) {
	for _, tc := range []struct {
		name, raw, path string
	}{
		{"case-variant field", `{"Contract":"implementation_result","summary":"done","reference":"artifact"}`, "$.Contract"},
		{"explicit null", `{"contract":"implementation_result","summary":"done","reference":"artifact","verdict":null}`, "$.verdict"},
		{"nested case-variant field", `{"contract":"implementation_result","summary":"partial","stop":{"Reason":"blocked","completed":[],"remaining":["finish"],"evidence":["source"],"resume_condition":"input arrives","next_action":"resume"}}`, "$.stop.Reason"},
		{"nested explicit null", `{"contract":"implementation_result","summary":"partial","stop":{"reason":"blocked","completed":[],"remaining":["finish"],"evidence":["source"],"resume_condition":"input arrives","next_action":"resume","missing_prerequisite":null}}`, "$.stop.missing_prerequisite"},
		{"nested unknown field", `{"contract":"implementation_result","summary":"partial","stop":{"reason":"blocked","completed":[],"remaining":["finish"],"evidence":["source"],"resume_condition":"input arrives","next_action":"resume","unexpected":true}}`, "$.stop.unexpected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeRoleSubmission([]byte(tc.raw), "implementation_result")
			validation := submissionValidation(err)
			if validation.Code != SubmissionCodeInvalid || len(validation.Issues) != 1 || validation.Issues[0].Path != tc.path {
				t.Fatal(validation)
			}
		})
	}
}

func workStopFixture() *WorkStop {
	return &WorkStop{Reason: "input unavailable", Completed: []string{"inspected current source"}, Remaining: []string{"finish admitted work"}, Evidence: []string{"source:input"}, ResumeCondition: "input is supplied", NextAction: "supply the input"}
}
