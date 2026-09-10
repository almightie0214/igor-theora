package studio

import (
	"context"
	"database/sql"
	"errors"
)

type EvidenceKind string

const (
	EvidenceInvocation       EvidenceKind = "invocation"
	EvidenceUsage            EvidenceKind = "usage"
	EvidenceSelectionFailure EvidenceKind = "selection_failure"
)

// EvidenceCommand links exact durable invocation/usage material, never secret
// bytes. It reports observations, not reservation authority or Flow settlement.
// Additional event kinds are introduced with their owning runtime boundaries.
type EvidenceCommand struct {
	Lane       LaneRef
	Run        AgentRunID
	Command    string
	Kind       EvidenceKind
	Invocation string
	Reference  string
	Digest     [32]byte
}
type ExecutionEvidence struct {
	Sequence   int64
	Run        AgentRunID
	Command    string
	Kind       EvidenceKind
	Invocation string
	Reference  string
	Digest     [32]byte
}

func (s *Store) AppendEvidence(ctx context.Context, c EvidenceCommand) (out ExecutionEvidence, err error) {
	if !validKey(c.Command) || !validKey(c.Invocation) || !validKey(c.Reference) || c.Digest == ([32]byte{}) {
		return out, errors.New("invalid evidence identity")
	}
	if c.Kind != EvidenceInvocation && c.Kind != EvidenceUsage && c.Kind != EvidenceSelectionFailure {
		return out, errors.New("unsupported evidence kind")
	}
	out = ExecutionEvidence{Run: c.Run, Command: c.Command, Kind: c.Kind, Invocation: c.Invocation, Reference: c.Reference, Digest: c.Digest}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		var old ExecutionEvidence
		var digest []byte
		e := tx.QueryRowContext(ctx, `SELECT sequence,kind,invocation,reference,digest FROM studio_run_evidence WHERE run_id=? AND command=?`, c.Run, c.Command).Scan(&old.Sequence, &old.Kind, &old.Invocation, &old.Reference, &digest)
		if e == nil {
			if old.Kind != c.Kind || old.Invocation != c.Invocation || old.Reference != c.Reference || string(digest) != string(c.Digest[:]) {
				return ErrConflict
			}
			out.Sequence = old.Sequence
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		result, e := tx.ExecContext(ctx, `INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, c.Run, c.Command, c.Kind, c.Invocation, c.Reference, c.Digest[:])
		if e != nil {
			return e
		}
		out.Sequence, e = result.LastInsertId()
		return e
	})
	if err != nil {
		return ExecutionEvidence{}, err
	}
	return out, nil
}
func (s *Store) QueryEvidence(ctx context.Context, lane LaneRef, run AgentRunID, after int64, limit int) (out []ExecutionEvidence, err error) {
	if after < 0 || limit < 1 || limit > MaxQueryEntries {
		return nil, errors.New("invalid evidence page bounds")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, run); e != nil {
			return e
		}
		rows, e := tx.QueryContext(ctx, `SELECT sequence,command,kind,invocation,reference,digest FROM studio_run_evidence WHERE run_id=? AND sequence>? ORDER BY sequence LIMIT ?`, run, after, limit)
		if e != nil {
			return e
		}
		defer rows.Close()
		out = []ExecutionEvidence{}
		for rows.Next() {
			entry := ExecutionEvidence{Run: run}
			var digest []byte
			if e = rows.Scan(&entry.Sequence, &entry.Command, &entry.Kind, &entry.Invocation, &entry.Reference, &digest); e != nil {
				return e
			}
			if len(digest) != 32 {
				return errors.New("invalid stored evidence digest")
			}
			copy(entry.Digest[:], digest)
			out = append(out, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
