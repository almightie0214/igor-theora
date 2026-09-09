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
	_, err := tx.ExecContext(ctx, `INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, binding.AgentRun, reference, kind, binding.Invocation, reference, digest[:])
	return err
}
