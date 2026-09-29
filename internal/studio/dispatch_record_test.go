package studio

import (
	"encoding/json"
	"testing"
)

func TestDispatchRecordReadsStoredInvocationPayload(t *testing.T) {
	// Immutable evidence layout, independent of the runtime Go field split.
	raw := []byte(`{"Dispatch":"stored-call","OAuth":{"Grant":{},"Request":{"id":"stored-invocation","output_contract":"text"},"Events":[{"invocation":"stored-invocation","id":"event","kind":"content","content":{"id":"item","kind":"text","role":"assistant","text":"retained output"}}],"Result":{"invocation":"stored-invocation","terminal":{"effect":"ended"}},"NoDispatch":false}}`)
	var d DispatchEvidence
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.Invocation == nil || d.OAuth == nil || d.Invocation.Request.ID != "stored-invocation" || d.Invocation.Events[0].Content.Text != "retained output" || d.Invocation.Result.Terminal.Effect != "ended" {
		t.Fatal("stored invocation became unavailable", d)
	}
	encoded, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var layout map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &layout); err != nil || layout["OAuth"] == nil || layout["Invocation"] != nil {
		t.Fatal("writer changed the durable payload location", string(encoded), err)
	}
	// A provider-neutral record does not invent OAuth transport/private material.
	d.OAuth = nil
	encoded, err = json.Marshal(d)
	if err != nil || json.Unmarshal(encoded, &d) != nil || d.Invocation == nil || d.OAuth != nil {
		t.Fatal("common invocation acquired OAuth metadata", err)
	}
}
