package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// PendingRetiredExecutionRequests returns original claims for observation only.
// These identities cannot authorize admission, claim takeover or dispatch.
func (r Root) PendingRetiredExecutionRequests(ctx context.Context, project ProjectKey) (out []ExecutionRequest, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT e.evidence FROM flow_execution_records r
 JOIN flow_workflows w ON w.project=r.project AND w.id=r.workflow_id
 JOIN flow_current_workflows current ON current.project=w.project AND current.task_id=w.task_id AND current.workflow_id<>w.id
 JOIN flow_claims c ON c.project=r.project AND c.run_id=r.id
 JOIN flow_events e ON e.project=r.project AND e.run_id=r.id
 WHERE r.project=? AND c.state IN ('active','quarantined')
 AND NOT EXISTS(SELECT 1 FROM flow_execution_observations o WHERE o.project=r.project AND o.run_id=r.id)
 AND json_extract(e.evidence,'$.Request.RunID')=r.id
 AND json_extract(e.evidence,'$.Request.Epoch')=c.epoch
 AND json_extract(e.evidence,'$.Request.ClaimToken')=c.claim_token
 ORDER BY r.execution_sequence,r.id,e.sequence DESC`, project)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[string]bool{}
		for rows.Next() {
			var raw []byte
			var receipt ClaimReceipt
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &receipt); err != nil {
				return err
			}
			if receipt.Request == nil || receipt.Request.Project != project {
				return ErrStaleRun
			}
			if !seen[receipt.Request.RunID] {
				seen[receipt.Request.RunID] = true
				out = append(out, *receipt.Request)
			}
		}
		return rows.Err()
	})
	return
}
