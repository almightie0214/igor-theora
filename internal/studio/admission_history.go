package studio

import (
	"bytes"
	"encoding/json"
	"io"
)

// Historical admission bytes remain in studio_runs, and their digest is computed
// before decoding. Only the two retired authority fields are recognized here.
// Reading them never makes that execution admissible again.
func (r *WorkExecutionRequest) UnmarshalJSON(raw []byte) error {
	type requestFields WorkExecutionRequest
	var fields requestFields
	wire := struct {
		*requestFields
		Epoch      json.RawMessage
		ClaimToken json.RawMessage
	}{requestFields: &fields}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&wire); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return ErrConflict
	}
	*r = WorkExecutionRequest(fields)
	r.recordedAuthority = len(wire.Epoch) != 0 || len(wire.ClaimToken) != 0
	return nil
}
