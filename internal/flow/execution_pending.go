package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

// PendingExecutionRequests returns exact current claims whose Studio result has
// not yet been observed. It grants no new authority and is used only to restore
// retained work before fresh admission.
func (r Root) PendingExecutionRequests(ctx context.Context, project ProjectKey) (out []ExecutionRequest, err error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT e.evidence FROM flow_execution_records r
 JOIN flow_current_workflows current ON current.project=r.project AND current.workflow_id=r.workflow_id
 JOIN flow_claims c ON c.project=r.project AND c.run_id=r.id AND c.epoch=r.epoch AND c.claim_token=r.claim_token
 JOIN flow_events e ON e.project=r.project AND e.run_id=r.id
 WHERE r.project=? AND r.state='running' AND c.state IN ('active','quarantined')
 AND json_extract(e.evidence,'$.Request.RunID')=r.id ORDER BY execution_sequence,r.id,e.sequence DESC`, project)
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
			if json.Unmarshal(raw, &receipt) != nil || receipt.Request == nil || receipt.Request.Project != project || seen[receipt.Request.RunID] {
				continue
			}
			seen[receipt.Request.RunID] = true
			out = append(out, *receipt.Request)
		}
		return rows.Err()
	})
	return out, err
}
