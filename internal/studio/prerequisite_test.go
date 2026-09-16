package studio

import (
	"encoding/json"
	"testing"
)

func TestPrerequisiteInputAdditionFences(t *testing.T) {
	old := json.RawMessage(`{"specification":{"ID":"spec"},"workspace":{"ID":"workspace"}}`)
	good := json.RawMessage(`{"specification":{"ID":"spec"},"workspace":{"ID":"workspace"},"prerequisite":{"ID":"result","ProducerRun":"C","Type":"flow.development.implementation"}}`)
	for _, tc := range []struct {
		name string
		raw  json.RawMessage
		want bool
	}{
		{"exact new result", good, true},
		{"unchanged", old, false},
		{"replace original", json.RawMessage(`{"specification":{"ID":"changed"},"workspace":{"ID":"workspace"},"prerequisite":{"ID":"result","ProducerRun":"C","Type":"flow.development.implementation"}}`), false},
		{"unbound result", json.RawMessage(`{"specification":{"ID":"spec"},"workspace":{"ID":"workspace"},"prerequisite":{"ID":"result","Type":"flow.development.implementation"}}`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := prerequisiteInputAddition(tc.raw, old, "prerequisite"); got != tc.want {
				t.Fatal(got)
			}
		})
	}
}

func TestMissingPrerequisiteSubmission(t *testing.T) {
	o := &LoopOutput{Contract: "implementation_result", Summary: "partial work retained", Stop: &WorkStop{Reason: "missing input", Completed: []string{"partial work"}, Remaining: []string{"finish work"}, Evidence: []string{"source inspection"}, ResumeCondition: "input is accepted", NextAction: "produce the input", MissingPrerequisite: &MissingPrerequisiteReport{Reason: "missing calculation", Resume: "continue original work"}}}
	if err := validateLoopOutput(o, o.Contract); err != nil {
		t.Fatal(err)
	}
	for _, contract := range []string{"findings_and_verdict", "repair_proposal", "revised_artifact"} {
		copy := *o
		copy.Contract = contract
		if validateLoopOutput(&copy, contract) == nil {
			t.Fatal("other Role reported an implementation blockage", contract)
		}
	}
	o.Reference = "completed implementation"
	if validateLoopOutput(o, o.Contract) == nil {
		t.Fatal("mixed completion/blockage accepted")
	}
}
