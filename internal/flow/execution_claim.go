package flow

import (
	"context"
	"database/sql"
	"errors"
)

// ExecutionClaim is a captured existing Flow claim, not a new authority source.
type ExecutionClaim struct {
	Project           ProjectKey
	RunID, ClaimToken string
	Epoch             int64
}

// WithExecutionClaim sequences a short owner commit against takeover using the
// existing admission mutex. The callback must not call back into Flow or perform remote/process effects.
func (r Root) WithExecutionClaim(ctx context.Context, claim ExecutionClaim, apply func() error) error {
	if r.store == nil || apply == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := r.store.write(ctx, func(tx *sql.Tx) error { return r.store.validateExecutionClaim(ctx, tx, claim) }); err != nil {
		return err
	}
	return apply()
}

func (s *store) validateExecutionClaim(ctx context.Context, tx *sql.Tx, c ExecutionClaim) error {
	if s.runtime.epoch == 0 || s.runtime.epoch != c.Epoch {
		return ErrStaleRun
	}
	var state, token string
	var epoch int64
	err := tx.QueryRowContext(ctx, "SELECT state,epoch,claim_token FROM flow_runs WHERE project=? AND id=?", c.Project, c.RunID).Scan(&state, &epoch, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrStaleRun
	}
	if err != nil {
		return err
	}
	if state != "running" || epoch != c.Epoch || token != c.ClaimToken {
		return ErrStaleRun
	}
	held, err := effectiveExecutionHoldForRun(ctx, tx, c.Project, c.RunID)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	deadline, ok := s.runtime.deadlines[c.RunID]
	if !ok || !s.runtime.policy.Now().Before(deadline) {
		return ErrStaleRun
	}
	return nil
}
