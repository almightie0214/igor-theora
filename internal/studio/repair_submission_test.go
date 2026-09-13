package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

const repairSubmissionSample = `{"contract":"repair_proposal","summary":"inspect the conflict","source_notification":"source","expected_revision":2,"target":"target","head":"head","implementation":"commit","merge_bases":["base"],"evidence_reference":"evidence","effect_state":"ended","action":"reprepare","rationale":"preserve scope"}`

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
