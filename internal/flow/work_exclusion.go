package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
)

// An accepted typed outcome excludes only its unselected branch. A join with
// another applicable prerequisite retains its AND obligation.
func conditionalWorkExclusion(g WorkflowSpecification, id WorkID, units map[WorkID]WorkSnapshot, reasons []DecisionReason) WorkID {
	for _, r := range reasons {
		source := units[r.SourceWork]
		if r.Code == "branch_not_selected" && r.WorkDependency.Kind == OnOutcome && source.State == WorkSucceeded && source.AcceptedRun != "" {
			return r.SourceWork
		}
	}
	var source WorkID
	for _, d := range g.Requirements {
		if d.To != id || d.Kind == RequiresTerminal || d.Kind == OrdersAfter {
			continue
		}
		prior := units[d.From].ExclusionSource
		if prior == "" {
			return ""
		}
		source = prior
	}
	return source
}

func persistWorkExclusion(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string, id, source WorkID, s DecisionSnapshot) error {
	var existing WorkID
	err := tx.QueryRowContext(ctx, `SELECT source_work FROM flow_work_exclusions WHERE project=? AND workflow_id=? AND id=?`, project, workflow, id).Scan(&existing)
	if err == nil {
		if existing != source {
			return ErrStaleRun
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	producer := s.Units[source]
	if producer.State != WorkSucceeded || producer.AcceptedRun == "" {
		return ErrStaleRun
	}
	digest, err := acceptedWorkEvidenceDigest(ctx, tx, project, workflow, source, producer.AcceptedRun)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_exclusions VALUES(?,?,?,?,?,?)`, project, workflow, id, source, producer.AcceptedRun, digest)
	return err
}

func acceptedWorkEvidenceDigest(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string, work WorkID, execution string) ([]byte, error) {
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT observation_digest FROM flow_work_results WHERE project=? AND execution_id=?`, project, execution).Scan(&digest)
	if err == nil {
		return digest, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// Native owner reconciliation may accept an exact preserved receipt without
	// manufacturing a model observation. Its immutable completion carries proof.
	var receipt []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_completion_checkpoints WHERE project=? AND workflow_id=? AND work_unit=? AND source_execution=?`, project, workflow, work, execution).Scan(&receipt)
	if err != nil {
		return nil, err
	}
	value := sha256.Sum256(receipt)
	return value[:], nil
}
