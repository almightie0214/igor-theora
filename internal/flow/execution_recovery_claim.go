package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// The operation keeps its producer claim. A stopped takeover must authenticate
// its separate recorded claim, not substitute current tokens into that origin.
func readOperationRecoveryClaim(ctx context.Context, tx *sql.Tx, origin ExecutionRequest, epoch int64, token string) (ExecutionRequest, error) {
	current, err := readRecordedExecutionClaim(ctx, tx, origin.Project, origin.RunID, epoch, token)
	if err != nil {
		return current, err
	}
	identity := current
	identity.Epoch, identity.ClaimToken, identity.ResumeExisting = origin.Epoch, origin.ClaimToken, origin.ResumeExisting
	if !reflect.DeepEqual(identity, origin) || epoch < origin.Epoch || ((epoch != origin.Epoch || token != origin.ClaimToken) && !current.ResumeExisting) {
		return current, ErrStaleRun
	}
	return current, nil
}

// Reading an authentic historical Flow claim does not renew its authority.
func readRecordedExecutionClaim(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, epoch int64, token string) (out ExecutionRequest, err error) {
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
			if q.Project == project && q.RunID == run && q.Epoch == epoch && q.ClaimToken == token {
				return q, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, ErrStaleRun
}
