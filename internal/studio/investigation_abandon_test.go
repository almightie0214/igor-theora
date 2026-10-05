package studio

import (
	"encoding/json"
	"testing"
)

func TestInvestigationAbandonSubmissionOnlyAcceptsConflict(t *testing.T) {
	var envelope map[string]any
	if err := json.Unmarshal([]byte(prerequisiteInvestigationSubmissionSample), &envelope); err != nil {
		t.Fatal(err)
	}
	plan := envelope["investigation"].(map[string]any)
	delete(plan, "Prerequisite")
	plan["Conflict"] = map[string]any{"Action": "abandon"}
	for _, action := range []string{"abandon", "continue_work", "observe", "user_decision"} {
		envelope["action"] = action
		raw, _ := json.Marshal(envelope)
		output, err := decodeRoleSubmission(raw, "repair_proposal")
		if err == nil {
			err = validateLoopOutput(output, "repair_proposal")
		}
		if (err == nil) != (action == "abandon") {
			t.Fatal(action, err)
		}
	}
	envelope["action"] = "abandon"
	delete(plan, "Conflict")
	plan["ResumeCondition"] = map[string]any{"Input": "specification", "Digest": [32]byte{1}}
	raw, _ := json.Marshal(envelope)
	output, err := decodeRoleSubmission(raw, "repair_proposal")
	if err == nil {
		err = validateLoopOutput(output, "repair_proposal")
	}
	if err == nil {
		t.Fatal("ordinary investigation abandoned")
	}
}
