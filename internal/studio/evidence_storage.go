package studio

import (
	"context"
	"database/sql"
	"errors"
)

// Internal producers validate their payload; this boundary validates the common
// append-only envelope inside the canonical owner's transaction.
func validEvidenceKind(kind EvidenceKind) bool {
	if len(kind) == 0 || len(kind) > 64 || kind[0] < 'a' || kind[0] > 'z' {
		return false
	}
	for _, c := range kind {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func appendEvidenceTx(ctx context.Context, tx *sql.Tx, c EvidenceCommand) (out ExecutionEvidence, err error) {
	if !validEvidenceKind(c.Kind) || !validKey(c.Command) || (c.Invocation != "" && !validKey(c.Invocation)) || !validKey(c.Reference) || c.Digest == ([32]byte{}) {
		return out, errors.New("invalid evidence envelope")
	}
	out = ExecutionEvidence{Run: c.Run, Command: c.Command, Kind: c.Kind, Invocation: c.Invocation, Reference: c.Reference, Digest: c.Digest}
	var old ExecutionEvidence
	var digest []byte
	err = tx.QueryRowContext(ctx, `SELECT e.sequence,e.kind,e.invocation,e.reference,e.digest,COALESCE(t.recorded_at,'') FROM studio_run_evidence e LEFT JOIN studio_run_log_times t ON t.sequence=e.sequence WHERE e.run_id=? AND e.command=?`, c.Run, c.Command).Scan(&old.Sequence, &old.Kind, &old.Invocation, &old.Reference, &digest, &old.RecordedAt)
	if err == nil {
		if old.Kind != c.Kind || old.Invocation != c.Invocation || old.Reference != c.Reference || string(digest) != string(c.Digest[:]) {
			return ExecutionEvidence{}, ErrConflict
		}
		out.Sequence = old.Sequence
		out.RecordedAt = old.RecordedAt
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, c.Run, c.Command, c.Kind, c.Invocation, c.Reference, c.Digest[:])
	if err != nil {
		return out, err
	}
	out.Sequence, err = result.LastInsertId()
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT recorded_at FROM studio_run_log_times WHERE sequence=?`, out.Sequence).Scan(&out.RecordedAt)
	}
	return out, err
}
