package flow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

// Only NodeRun origins are admitted. Room dispatch remains unsupported.
type ReserveCallCommand struct {
	Project                        ProjectKey
	CommandID, RunID, ClaimToken   string
	Epoch                          int64
	AgentRun, Invocation, Dispatch string
	Route                          CallRoute
}

// A replayed receipt is evidence, not permission to send another HTTP request.
// Holds have no automatic expiry; settlement must prove remote termination.
type CallReservationReceipt struct {
	ReservationID string
	Binding       ReserveCallCommand
	Reason        string
	Replayed      bool
}

func (r Root) ReserveCall(ctx context.Context, c ReserveCallCommand, claim ExecutionClaim) (CallReservationReceipt, error) {
	var out CallReservationReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	for _, text := range []string{c.RunID, c.ClaimToken, c.AgentRun, c.Invocation, c.Dispatch} {
		if !validCallText(text) {
			return out, ErrCallRoute
		}
	}
	if !c.Route.valid() || c.Epoch <= 0 {
		return out, ErrCallRoute
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("reserve_call", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil {
			return err
		}
		if found {
			out.Replayed = true
			return nil
		}
		if claim.Project != c.Project || claim.RunID != c.RunID {
			return ErrStaleRun
		}
		if err = r.store.validateCallOrigin(ctx, tx, claim.callOrigin()); err != nil {
			return err
		}
		available, err := callCapacity(ctx, tx, c)
		if err != nil {
			return err
		}
		out.Binding = c
		if !available {
			out.Reason = "capacity_wait"
		} else {
			if err = insertCallReservation(ctx, tx, c, &out); err != nil {
				return err
			}
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Invocation, c.RunID, digest, out)
	})
	if err != nil {
		return CallReservationReceipt{}, err
	}
	return out, nil
}

func (s *store) validateCallOrigin(ctx context.Context, tx *sql.Tx, c ReserveCallCommand) error {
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

func callCapacity(ctx context.Context, tx *sql.Tx, c ReserveCallCommand) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_call_routes WHERE route=?", canonicalJSON(c.Route)).Scan(&count); err != nil {
		return false, err
	}
	if count != 1 {
		return false, ErrCallRoute
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_call_reservations WHERE invocation=? OR dispatch=?", c.Invocation, c.Dispatch).Scan(&count); err != nil {
		return false, err
	}
	if count != 0 {
		return false, ErrIdempotencyConflict
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM flow_call_reservations r
 JOIN flow_call_states s ON s.reservation_id=r.id
 WHERE r.project=? AND r.run_id=? AND s.state='quarantined'`, c.Project, c.RunID).Scan(&count); err != nil {
		return false, err
	}
	if count != 0 {
		return false, ErrCallSettlement
	}
	for _, res := range c.Route.resources(CallLimits{}) {
		var capacity, used int64
		if err := tx.QueryRowContext(ctx, "SELECT capacity FROM flow_call_resources WHERE kind=? AND resource_key=?", res.kind, res.key).Scan(&capacity); err != nil {
			return false, err
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_call_holds WHERE kind=? AND resource_key=?", res.kind, res.key).Scan(&used); err != nil {
			return false, err
		}
		if used >= capacity {
			return false, nil
		}
	}
	return true, nil
}

func insertCallReservation(ctx context.Context, tx *sql.Tx, c ReserveCallCommand, out *CallReservationReceipt) error {
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return err
	}
	out.ReservationID = hex.EncodeToString(entropy[:])
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_call_reservations VALUES(?,?,?,?,?,?,?)", out.ReservationID, c.Project, c.RunID, c.AgentRun, c.Invocation, c.Dispatch, canonicalJSON(c)); err != nil {
		return err
	}
	for _, res := range c.Route.resources(CallLimits{}) {
		if _, err := tx.ExecContext(ctx, "INSERT INTO flow_call_holds VALUES(?,?,?)", out.ReservationID, res.kind, res.key); err != nil {
			return err
		}
	}
	return nil
}
