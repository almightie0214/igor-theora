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
	RecordedAt string
	Sequence   int64
	Run        AgentRunID
	Command    string
	Kind       EvidenceKind
	Invocation string
	Reference  string
	Digest     [32]byte
}

func (s *Store) appendEvidence(ctx context.Context, c EvidenceCommand) (out ExecutionEvidence, err error) {
	if !validKey(c.Command) || (c.Invocation != "" && !validKey(c.Invocation)) || !validKey(c.Reference) || c.Digest == ([32]byte{}) {
		return out, errors.New("invalid evidence identity")
	}
	if !validEvidenceKind(c.Kind) {
		return out, errors.New("unsupported evidence kind")
	}
	out = ExecutionEvidence{Run: c.Run, Command: c.Command, Kind: c.Kind, Invocation: c.Invocation, Reference: c.Reference, Digest: c.Digest}
	s.writer.Lock()
	defer s.writer.Unlock()
	err = s.transactionLocked(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		var e error
		out, e = appendEvidenceTx(ctx, tx, c)
		return e
	}, c.Kind != "public_observation")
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
		rows, e := tx.QueryContext(ctx, `SELECT e.sequence,e.command,e.kind,e.invocation,e.reference,e.digest,COALESCE(t.recorded_at,'') FROM studio_run_evidence e LEFT JOIN studio_run_log_times t ON t.sequence=e.sequence WHERE e.run_id=? AND e.sequence>? AND e.kind<>'public_observation' ORDER BY e.sequence LIMIT ?`, run, after, limit)
		if e != nil {
			return e
		}
		defer rows.Close()
		out = []ExecutionEvidence{}
		for rows.Next() {
			entry := ExecutionEvidence{Run: run}
			var digest []byte
			if e = rows.Scan(&entry.Sequence, &entry.Command, &entry.Kind, &entry.Invocation, &entry.Reference, &digest, &entry.RecordedAt); e != nil {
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
