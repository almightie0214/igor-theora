package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
)

// Dispatch projection commits with its canonical owner record. Only an evidence
// reference and digest cross the query boundary: never OAuth request/response
// content, credential material, or reservation authority. Distinct phases keep
// intent-without-response visible as unknown rather than a completed invocation.
func recordDispatchProjection(ctx context.Context, tx *sql.Tx, binding CallBinding, phase string, kind EvidenceKind, raw []byte) error {
	digest := sha256.Sum256(raw)
	reference := "dispatch/" + binding.Dispatch + "/" + phase
	_, err := appendEvidenceTx(ctx, tx, EvidenceCommand{Run: AgentRunID(binding.AgentRun), Command: reference, Kind: kind, Invocation: binding.Invocation, Reference: reference, Digest: digest})
	return err
}
