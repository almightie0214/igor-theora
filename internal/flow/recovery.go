package flow

import (
	"context"
	"database/sql"
)

// Recover checks incomplete ownership; only Claim may transfer an expired lease.
// Process loss never terminalizes a logical execution or settles its effects.
func (r Root) Recover(ctx context.Context) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if r.store.runtime.epoch == 0 {
		return ErrRuntimeUnavailable
	}
	return r.store.write(ctx, func(tx *sql.Tx) error { return validateRecoverableRuns(ctx, tx) })
}

func validateRecoverableRuns(ctx context.Context, tx *sql.Tx) error {
	var invalid int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_execution_records r WHERE r.state='running' AND (
 NOT EXISTS(SELECT 1 FROM flow_claims s WHERE s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token AND s.state='active') OR
 NOT EXISTS(SELECT 1 FROM flow_events e WHERE e.project=r.project AND e.run_id=r.id AND json_extract(e.evidence,'$.Request.RunID')=r.id))`).Scan(&invalid)
	if err != nil {
		return err
	}
	if invalid != 0 {
		return &IntegrityError{Detail: "incomplete execution lacks original claim or active slot"}
	}
	return nil
}
