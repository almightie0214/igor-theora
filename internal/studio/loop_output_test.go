package studio

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestLoopOutputPreservesFindingsPresence(t *testing.T) {
	for _, output := range []LoopOutput{
		{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}},
		{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "fail", Findings: []string{"issue"}},
		{Contract: "implementation_result", Summary: "implemented", Reference: "artifact-1"},
		{Contract: "revised_artifact", Summary: "revised", Reference: "artifact-2"},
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
