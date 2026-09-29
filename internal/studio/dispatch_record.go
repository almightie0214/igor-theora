package studio

import "encoding/json"

// The immutable record keeps one durable layout. OAuth is its existing payload
// key, not the runtime owner of provider-neutral invocation evidence. Keeping
// that key lets history and unsettled effects use their original stored bytes;
// there is no row conversion or alternate execution/decoding contract.
type dispatchRecord struct {
	dispatchFields
	Payload *dispatchPayload `json:"OAuth,omitempty"`
}

type dispatchFields DispatchEvidence

type dispatchPayload struct {
	*InvocationDispatchEvidence
	*OAuthDispatchEvidence
}

func (d DispatchEvidence) MarshalJSON() ([]byte, error) {
	r := dispatchRecord{dispatchFields: dispatchFields(d)}
	if d.Invocation != nil || d.OAuth != nil {
		r.Payload = &dispatchPayload{d.Invocation, d.OAuth}
	}
	return json.Marshal(r)
}

func (d *DispatchEvidence) UnmarshalJSON(raw []byte) error {
	var r dispatchRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	*d = DispatchEvidence(r.dispatchFields)
	if r.Payload != nil {
		d.Invocation, d.OAuth = r.Payload.InvocationDispatchEvidence, r.Payload.OAuthDispatchEvidence
	}
	return nil
}
