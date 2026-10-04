package flow

import (
	"context"
	"database/sql"
	"errors"
)

// ExecutionClaim identifies a single immutable execution. It cannot be reacquired.
type ExecutionClaim struct {
	Project ProjectKey
	RunID   string
}

// WithExecutionClaim serializes a short owner commit with Stop. The callback
// must not call Flow or perform remote/process effects.
func (r Root) WithExecutionClaim(ctx context.Context, c ExecutionClaim, apply func() error) error {
	if r.store == nil || apply == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := r.store.write(ctx, func(tx *sql.Tx) error { return r.store.validateExecutionClaim(ctx, tx, c) }); err != nil {
		return err
	}
	return apply()
}
func (s *store) validateExecutionClaim(ctx context.Context, tx *sql.Tx, c ExecutionClaim) error {
	if !s.runtime.initialized {
		return ErrStaleRun
	}
	if _, live := s.runtime.liveExecutions[c]; !live {
		return ErrStaleRun
	}
	var state string
	err := tx.QueryRowContext(ctx, "SELECT r.state FROM flow_execution_records r JOIN flow_current_workflows current ON current.project=r.project AND current.workflow_id=r.workflow_id JOIN flow_work_progress p ON p.project=r.project AND p.workflow_id=r.workflow_id AND p.id=r.work_unit AND p.current_execution=r.id WHERE r.project=? AND r.id=?", c.Project, c.RunID).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrStaleRun
	}
	if err != nil {
		return err
	}
	if state != "running" {
		return ErrStaleRun
	}
	held, err := effectiveExecutionHoldForRun(ctx, tx, c.Project, c.RunID)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	return validateSelectedWorkClaim(ctx, tx, c.Project, c.RunID)
}
