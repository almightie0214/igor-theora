package studio

import "encoding/json"

// These fields exist only in immutable evidence written before execution IDs
// became the sole work authority. They retain the original JSON field order and
// bytes when receipts and Git tags are authenticated. New evidence leaves them
// zero; no execution admission or resource decision reads them.
type recordedExecutionIdentity struct {
	Epoch      recordedEpoch `json:",omitzero"`
	ClaimToken recordedClaim `json:",omitzero"`
}

type recordedCallIdentity struct {
	ClaimToken recordedClaim `json:",omitzero"`
	Epoch      recordedEpoch `json:",omitzero"`
}

type recordedExecutionEpoch struct {
	Epoch recordedEpoch `json:",omitzero"`
}
type recordedFinalizationEpoch struct {
	FinalizationEpoch recordedEpoch `json:",omitzero"`
}
type recordedWorkspaceEpoch struct {
	WorkspaceEpoch recordedEpoch `json:",omitzero"`
}

// Presence is separate from value: old receipts can explicitly encode zero or
// an empty string. Comparable scalars preserve receipt equality after decoding.
type recordedEpoch struct { value int64; present bool }
func (r recordedEpoch) IsZero() bool { return !r.present }
func (r recordedEpoch) MarshalJSON() ([]byte,error) { return json.Marshal(r.value) }
func (r *recordedEpoch) UnmarshalJSON(raw []byte) error {
	if err:=json.Unmarshal(raw,&r.value);err!=nil{return err}
	r.present=true
	return nil
}

type recordedClaim struct { value string; present bool }
func (r recordedClaim) IsZero() bool { return !r.present }
func (r recordedClaim) MarshalJSON() ([]byte,error) { return json.Marshal(r.value) }
func (r *recordedClaim) UnmarshalJSON(raw []byte) error {
	if err:=json.Unmarshal(raw,&r.value);err!=nil{return err}
	r.present=true
	return nil
}
