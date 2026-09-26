package studio

import (
	"bytes"
	"encoding/json"
	"io"
)

type handoffClaimJSON struct {
	Claim    string
	Evidence []HandoffEvidenceBinding `json:",omitempty"`
}

type handoffBindingJSON struct {
	SourceResponseDigest [32]byte
	ProjectionDigest     [32]byte
	Claims               []handoffClaimJSON `json:",omitempty"`
	Unverified           []string           `json:",omitempty"`
	OmittedClaims        uint8              `json:",omitempty"`
	Partial              bool               `json:",omitempty"`
}

func (binding HandoffBinding) MarshalJSON() ([]byte, error) {
	wire := handoffBindingJSON{SourceResponseDigest: binding.SourceResponseDigest, ProjectionDigest: binding.ProjectionDigest, Unverified: append([]string(nil), binding.Unverified[:binding.UnverifiedCount]...), OmittedClaims: binding.OmittedClaims, Partial: binding.Partial}
	for i := range int(binding.ClaimCount) {
		claim := binding.Claims[i]
		wire.Claims = append(wire.Claims, handoffClaimJSON{Claim: claim.Claim, Evidence: append([]HandoffEvidenceBinding(nil), claim.Evidence[:claim.EvidenceCount]...)})
	}
	return json.Marshal(wire)
}

func (binding *HandoffBinding) UnmarshalJSON(raw []byte) error {
	var wire handoffBindingJSON
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&wire) != nil || decoder.Decode(new(any)) != io.EOF || len(wire.Claims) > MaxHandoffClaims || len(wire.Unverified) > MaxHandoffUnverified {
		return ErrConflict
	}
	var out HandoffBinding
	out.SourceResponseDigest, out.ProjectionDigest = wire.SourceResponseDigest, wire.ProjectionDigest
	out.UnverifiedCount = uint8(copy(out.Unverified[:], wire.Unverified))
	out.OmittedClaims, out.Partial = wire.OmittedClaims, wire.Partial
	for _, claim := range wire.Claims {
		if len(claim.Evidence) > MaxHandoffEvidenceRefs {
			return ErrConflict
		}
		sealed := HandoffClaimBinding{Claim: claim.Claim}
		sealed.EvidenceCount = uint8(copy(sealed.Evidence[:], claim.Evidence))
		out.Claims[out.ClaimCount] = sealed
		out.ClaimCount++
	}
	*binding = out
	return nil
}
