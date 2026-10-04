package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// The operation keeps its producer identity. Recovery authenticates
// its original receipt without granting the old execution new authority.
func readOperationRecoveryClaim(ctx context.Context, tx *sql.Tx, origin ExecutionRequest) (ExecutionRequest, error) {
	current, err := readRecordedExecutionClaim(ctx, tx, origin.Project, origin.RunID)
	if err != nil {
		return current, err
	}
	if !reflect.DeepEqual(current, origin) {
		return current, ErrStaleRun
	}
	return current, nil
}

// Reading an authentic historical Flow claim does not renew its authority.
func readRecordedExecutionClaim(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (out ExecutionRequest, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND command_id IS NOT NULL ORDER BY sequence DESC`, project, run)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return out, err
		}
		var receipt ClaimReceipt
		if json.Unmarshal(raw, &receipt) == nil && receipt.Request != nil {
			q := *receipt.Request
			if q.Project == project && q.RunID == run {
				return q, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, ErrStaleRun
}

// An execution's work authority ends independently of its observed result.
// An observed receipt alone is not termination: progress can still be running.
func requireOperationOwnerEnded(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) error {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM flow_executions e JOIN flow_work_progress p
 ON p.project=e.project AND p.workflow_id=e.workflow_id AND p.id=e.work_unit
 JOIN flow_current_workflows w ON w.project=e.project AND w.workflow_id=e.workflow_id
 WHERE e.project=? AND e.id=? AND p.state='running' AND p.current_execution=e.id)`, project, run).Scan(&active)
	if err != nil {
		return err
	}
	if active {
		return ErrOperationOwnerActive
	}
	return nil
}

// Compare typed origin fields while authenticating the retained original bytes
// separately. Historical receipt bytes never need to be re-encoded.
func matchesOperationClaim(raw []byte, q ExecutionRequest) bool {
	var original ExecutionRequest
	return json.Unmarshal(raw, &original) == nil && reflect.DeepEqual(original, q)
}
