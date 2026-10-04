package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// A stopped unknown preparation may already have an unadmitted generic
// Investigation source. Preserve that original evidence as an event before the
// owner-confirmed conflict enters the same Investigation consumer. Once analysis
// or a decision exists, its sealed source cannot be replaced by late evidence.
func persistRecoveredConflictInvestigation(ctx context.Context, tx *sql.Tx, rt *runtimeState, source ExecutionOperationSource, result SettleCommand, conflict *IntegrationConflictNotification) error {
	q := source.Request
	var raw, analysis, decision []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence,analysis,decision FROM flow_investigations WHERE project=? AND source=?`, q.Project, q.RunID).Scan(&raw, &analysis, &decision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var previous InvestigationSource
		if json.Unmarshal(raw, &previous) != nil || previous.ResultDigest != source.ResultDigest || previous.Conflict != nil || len(analysis) != 0 || len(decision) != 0 {
			return ErrInvestigation
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, previous.Incident, q.RunID, raw); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM flow_investigations WHERE project=? AND source=? AND analysis IS NULL AND decision IS NULL`, q.Project, q.RunID); err != nil {
			return err
		}
	}
	return persistConflictInvestigationSource(ctx, tx, rt, q, result, source.ResultDigest, conflict)
}
