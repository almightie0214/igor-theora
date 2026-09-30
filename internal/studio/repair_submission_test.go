package studio

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const repairSubmissionSample = `{"contract":"repair_proposal","summary":"inspect the conflict","source_notification":"source","expected_workflow_run":"workflow","target":"target","head":"head","implementation":"commit","merge_bases":["base"],"evidence_reference":"evidence","effect_state":"ended","action":"reprepare","rationale":"preserve scope"}`

const prerequisiteInvestigationSubmissionSample = `{"contract":"repair_proposal","summary":"insert prerequisite","action":"continue_work","investigation":{"Source":"run","ResultDigest":[1,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],"ExpectedWorkflowRun":"workflow","Guidance":"insert the missing work","Evidence":["specification"],"Prerequisite":{"Reason":"missing","Work":"derive","Result":"value","Role":"implementer","Input":"specification","Output":"implementation"}}}`

func TestNativeRepairProposalPreservesRoleSubmission(t *testing.T) {
	r, events := invocationFixture(), invocationEvents()
	r.OutputContract, r.Tools = "repair_proposal", nil
	events[1].Content = &InvocationContent{ID: "final", Kind: "text", Role: "assistant", Text: repairSubmissionSample}
	events[2].Terminal.Reason = "completed"
	calls, output, err := planNativeTurn(r, events)
	if err != nil || len(calls) != 0 || output == nil {
		t.Fatal(output, err)
	}
	canonical, err := canonicalJSONObject([]byte(repairSubmissionSample))
	if err != nil || !bytes.Equal(output.Submission, canonical) {
		t.Fatal("proposal source lost", err)
	}
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	var reopened LoopOutput
	if json.Unmarshal(raw, &reopened) != nil || validateLoopOutput(&reopened, "repair_proposal") != nil {
		t.Fatal("durable result envelope invalid")
	}
	if reopened.Reference != "" || reopened.Verdict != "" || len(reopened.Dispositions) != 0 {
		t.Fatal("proposal became an implementation/review result")
	}
}

func TestPrerequisiteInvestigationDoesNotRequireResumeCondition(t *testing.T) {
	output, err := decodeRoleSubmission([]byte(prerequisiteInvestigationSubmissionSample), "repair_proposal")
	if err != nil {
		t.Fatal(err)
	}
	if err = validateLoopOutput(output, "repair_proposal"); err != nil {
		t.Fatal(err)
	}
}

func TestPrerequisiteInvestigationRequiresContinueWork(t *testing.T) {
	for _, action := range []string{"observe", "user_decision"} {
		t.Run(action, func(t *testing.T) {
			raw := strings.Replace(prerequisiteInvestigationSubmissionSample, `"action":"continue_work"`, `"action":"`+action+`"`, 1)
			output, err := decodeRoleSubmission([]byte(raw), "repair_proposal")
			if err == nil {
				err = validateLoopOutput(output, "repair_proposal")
			}
			if err == nil {
				t.Fatal("accepted prerequisite plan with non-continuation action")
			}
		})
	}
}

func TestInvestigationFreshPerspectiveUsesCurrentWorkflow(t *testing.T) {
	for _, action := range []string{"continue_work", "observe", "user_decision"} {
		raw := strings.Replace(prerequisiteInvestigationSubmissionSample, `"Guidance":`, `"FreshPerspective":true,"Guidance":`, 1)
		raw = strings.Replace(raw, `"action":"continue_work"`, `"action":"`+action+`"`, 1)
		output, err := decodeRoleSubmission([]byte(raw), "repair_proposal")
		if err == nil {
			err = validateLoopOutput(output, "repair_proposal")
		}
		if (err == nil) != (action == "continue_work") {
			t.Fatal(action, err)
		}
	}
}

func TestRepairSubmissionReportsExactSchemaIssue(t *testing.T) {
	for name, tc := range map[string]struct{ raw, path, expected string }{
		"case variant":     {strings.Replace(repairSubmissionSample, `"contract":`, `"Contract":`, 1), "$.Contract", "a field defined by the admitted Role contract"},
		"explicit null":    {strings.Replace(repairSubmissionSample, `"summary":"inspect the conflict"`, `"summary":null`, 1), "$.summary", "a non-null field value"},
		"missing":          {strings.Replace(repairSubmissionSample, `,"target":"target"`, "", 1), "$.target", "non-empty string"},
		"unknown":          {strings.Replace(repairSubmissionSample, `,"rationale":`, `,"unexpected":true,"rationale":`, 1), "$.unexpected", "only contract, summary, source_notification, expected_workflow_run, target, head, implementation, merge_bases, evidence_reference, effect_state, action, rationale"},
		"wrong type":       {strings.Replace(repairSubmissionSample, `"expected_workflow_run":"workflow"`, `"expected_workflow_run":2`, 1), "$.expected_workflow_run", "non-empty string"},
		"empty workflow":   {strings.Replace(repairSubmissionSample, `"expected_workflow_run":"workflow"`, `"expected_workflow_run":""`, 1), "$.expected_workflow_run", "non-empty string"},
		"merge base shape": {strings.Replace(repairSubmissionSample, `"merge_bases":["base"]`, `"merge_bases":[]`, 1), "$.merge_bases", "non-empty array of unique non-empty strings"},
	} {
		t.Run(name, func(t *testing.T) {
			o, err := decodeRoleSubmission([]byte(tc.raw), "repair_proposal")
			if err == nil {
				err = validateLoopOutput(o, "repair_proposal")
			}
			validation := submissionValidation(err)
			if validation.Code != SubmissionCodeInvalid || len(validation.Issues) != 1 || validation.Issues[0].Path != tc.path || validation.Issues[0].Expected != tc.expected {
				t.Fatal(validation)
			}
		})
	}
}

func TestRepairSubmissionRejectsMergeBaseIdentityCharacters(t *testing.T) {
	for name, base := range map[string]string{
		"unicode whitespace": `ba\u00a0se`,
		"control":            `ba\u0000se`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(repairSubmissionSample, `"merge_bases":["base"]`, `"merge_bases":["`+base+`"]`, 1)
			output, err := decodeRoleSubmission([]byte(raw), "repair_proposal")
			if err == nil {
				err = validateLoopOutput(output, "repair_proposal")
			}
			validation := submissionValidation(err)
			issues := roleCorrectionIssues("repair_proposal", validation.Issues)
			if validation.Code != SubmissionCodeInvalid || len(issues) != 1 {
				t.Fatal(validation)
			}
			issue := issues[0]
			if issue.Path != "$.merge_bases[0]" || issue.Expected != "string without whitespace or control characters" || issue.Reason != "merge base is not a valid identity" {
				t.Fatal(issue)
			}
		})
	}
}

func TestRepairSubmissionRejectsMalformedOrCrossRolePayload(t *testing.T) {
	for _, raw := range []string{
		`{"contract":"repair_proposal","summary":"missing evidence"}`,
		`{"contract":"repair_proposal","contract":"repair_proposal"}`,
		`null`, repairSubmissionSample + ` {}`,
	} {
		output, err := decodeRoleSubmission([]byte(raw), "repair_proposal")
		if err == nil && validateLoopOutput(output, "repair_proposal") == nil {
			t.Fatal("invalid proposal accepted", raw)
		}
	}
	output, err := decodeRoleSubmission([]byte(repairSubmissionSample), "repair_proposal")
	if err != nil {
		t.Fatal(err)
	}
	output.Contract, output.Reference = "implementation_result", "artifact"
	if validateLoopOutput(output, "implementation_result") == nil {
		t.Fatal("proposal envelope accepted for another Role")
	}
}
