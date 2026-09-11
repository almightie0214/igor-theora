package flow

import (
	"context"
	"database/sql"
)

// ExecutionClaim is a captured existing Flow claim, not a new authority source.
// It stays separate from a call's immutable historical reservation binding.
type ExecutionClaim struct {
	Project           ProjectKey
	RunID, ClaimToken string
	Epoch             int64
}

func (c ReserveCallCommand) ExecutionClaim() ExecutionClaim {
	return ExecutionClaim{Project: c.Project, RunID: c.RunID, ClaimToken: c.ClaimToken, Epoch: c.Epoch}
}

func (c ExecutionClaim) callOrigin() ReserveCallCommand {
	return ReserveCallCommand{Project: c.Project, RunID: c.RunID, ClaimToken: c.ClaimToken, Epoch: c.Epoch}
}

// WithExecutionClaim sequences a short owner commit against takeover using the
// existing admission mutex. The callback must not call back into Flow or perform remote/process effects.
func (r Root) WithExecutionClaim(ctx context.Context, claim ExecutionClaim, apply func() error) error {
	if r.store == nil || apply == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := r.store.write(ctx, func(tx *sql.Tx) error { return r.store.validateCallOrigin(ctx, tx, claim.callOrigin()) }); err != nil {
		return err
	}
	return apply()
}
