package flow

import (
	"context"
	"database/sql"
)

// Recover checks immutable origin evidence. Only startup, after exclusive OS
// containment, interrupts executors; elapsed time never transfers authority.
func (r Root) Recover(ctx context.Context) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if !r.store.runtime.initialized {
		return ErrRuntimeUnavailable
	}
	return r.store.write(ctx, func(tx *sql.Tx) error { return validateRecoverableRuns(ctx, tx) })
}
func validateRecoverableRuns(ctx context.Context, tx *sql.Tx) error {
	var invalid int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_execution_records r WHERE r.state='running' AND NOT EXISTS(SELECT 1 FROM flow_events e WHERE e.project=r.project AND e.run_id=r.id AND json_extract(e.evidence,'$.Request.RunID')=r.id)").Scan(&invalid)
	if err != nil {
		return err
	}
	if invalid != 0 {
		return &IntegrityError{Detail: "incomplete execution lacks original claim"}
	}
	return nil
}

// The original current_execution pointer retains continuation and accounting
// lineage until ordinary admission atomically creates and selects a new ID.
func interruptExecutions(ctx context.Context, tx *sql.Tx) error {
	if err := validateRecoverableRuns(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE flow_work_progress SET
 state='pending',reason='[{"Code":"executor_interrupted"}]'
 WHERE state='running' AND NOT EXISTS(SELECT 1 FROM flow_execution_observations o WHERE o.project=flow_work_progress.project AND o.run_id=current_execution)`)
	return err
}
