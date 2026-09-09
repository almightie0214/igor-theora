package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

// ExecutionRun exposes immutable history identity without claim tokens, private
// context, credentials or host filesystem paths from the admission manifest.
type ExecutionRun struct {
	ID             AgentRunID
	NodeRun        string
	Goal           string
	Task           string
	Node           string
	Lane           LaneRef
	ManifestDigest [32]byte
	CrewDigest     [32]byte
	Profile        string
	ApprovalID     string
}

type ExecutionQuery struct {
	Runs      []ExecutionRun
	Events    []ExecutionEvidence
	HighWater int64
	Next      int64
	More      bool
	Reset     bool
	Revision  [32]byte
}

// QueryExecution reads Project-scoped history and evidence in a single snapshot.
// It does not admit, invoke, reconcile, refresh credentials or settle any Run.
func (s *Store) QueryExecution(ctx context.Context, project string, after int64, limit int) (out ExecutionQuery, err error) {
	if !validKey(project) || after < 0 || limit < 1 || limit > MaxQueryEntries {
		return out, errors.New("invalid execution query")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		if out.Runs, e = executionHistory(ctx, tx, project); e != nil {
			return e
		}
		return executionEvents(ctx, tx, project, after, limit, &out)
	})
	if err != nil {
		return ExecutionQuery{}, err
	}
	raw, err := json.Marshal(struct {
		Runs      []ExecutionRun
		HighWater int64
	}{out.Runs, out.HighWater})
	if err != nil {
		return ExecutionQuery{}, err
	}
	out.Revision = sha256.Sum256(raw)
	return out, nil
}

func executionHistory(ctx context.Context, tx *sql.Tx, project string) ([]ExecutionRun, error) {
	rows, err := tx.QueryContext(ctx, "SELECT run_id,node_run,admission FROM studio_runs WHERE project=? ORDER BY run_id", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExecutionRun{}
	for rows.Next() {
		var item ExecutionRun
		var raw []byte
		if err := rows.Scan(&item.ID, &item.NodeRun, &raw); err != nil {
			return nil, err
		}
		var admission AdmissionSnapshot
		if err := json.Unmarshal(raw, &admission); err != nil {
			return nil, err
		}
		if admission.Origin.NodeRun == nil || admission.Lane.Room.Project != project {
			return nil, ErrConflict
		}
		origin := admission.Origin.NodeRun
		item.Goal, item.Task, item.Node = string(origin.Goal), string(origin.Task), string(origin.Node)
		item.Lane, item.CrewDigest = admission.Lane, admission.CrewDigest
		item.ManifestDigest = sha256.Sum256(raw)
		item.Profile, item.ApprovalID = admission.Execution.Profile, admission.Execution.ApprovalID
		out = append(out, item)
	}
	return out, rows.Err()
}

func executionEvents(ctx context.Context, tx *sql.Tx, project string, after int64, limit int, out *ExecutionQuery) error {
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=?`, project).Scan(&out.HighWater); err != nil {
		return err
	}
	if after > out.HighWater {
		after, out.Reset = 0, true
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.sequence,e.run_id,e.command,e.kind,e.invocation,e.reference,e.digest FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=? AND e.sequence>? AND e.sequence<=? ORDER BY e.sequence LIMIT ?`, project, after, out.HighWater, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	out.Events, out.Next = []ExecutionEvidence{}, after
	for rows.Next() {
		var item ExecutionEvidence
		var digest []byte
		if err := rows.Scan(&item.Sequence, &item.Run, &item.Command, &item.Kind, &item.Invocation, &item.Reference, &digest); err != nil {
			return err
		}
		if len(digest) != 32 {
			return errors.New("invalid stored evidence digest")
		}
		if len(out.Events) == limit {
			out.More = true
			break
		}
		copy(item.Digest[:], digest)
		out.Events = append(out.Events, item)
		out.Next = item.Sequence
	}
	return rows.Err()
}
