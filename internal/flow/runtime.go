package flow

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrStaleRun = errors.New("stale_run")
var ErrRuntimeUnavailable = errors.New("runtime_unavailable")

// RuntimePolicy is explicit; Now must retain monotonic observations within this
// process (time.Now does). A test clock must not move its elapsed time backwards.
type RuntimePolicy struct {
	Capacity      int
	LeaseDuration time.Duration
	Now           func() time.Time
}
type runtimeState struct {
	epoch     int64
	policy    RuntimePolicy
	deadlines map[string]time.Time
	retries   map[string]time.Time
}

// Initialize requires the caller's exclusive data-directory lock. Epoch issuance
// and old-owner recovery commit together before admission opens. The same live
// Root (including value copies) cannot initialize twice.
func (r Root) Initialize(ctx context.Context, p RuntimePolicy) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if p.Capacity <= 0 || p.LeaseDuration <= 0 {
		return invalid(InvalidPolicy, "runtime", "positive capacity and lease required")
	}
	if p.Now == nil {
		p.Now = time.Now
	}
	var epoch int64
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		if r.store.runtime.epoch != 0 {
			return ErrRuntimeUnavailable
		}
		var slots int
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(max(slot),0) FROM flow_slots").Scan(&slots); err != nil {
			return err
		}
		if slots > p.Capacity {
			return invalid(InvalidPolicy, "capacity", "existing ownership exceeds capacity")
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO flow_epochs(started_utc) VALUES(?)", p.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		epoch, err = result.LastInsertId()
		if err != nil {
			return err
		}
		_, err = recoverRuns(ctx, tx, runtimeState{epoch: epoch, policy: p})
		return err
	})
	if err != nil {
		return err
	}
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	if r.store.runtime.epoch != 0 {
		return ErrRuntimeUnavailable
	}
	r.store.runtime = runtimeState{epoch: epoch, policy: p, deadlines: make(map[string]time.Time), retries: make(map[string]time.Time)}
	return nil
}

type RenewLeaseCommand struct {
	Project    ProjectKey
	CommandID  string
	RunID      string
	Epoch      int64
	ClaimToken string
}
type LeaseReceipt struct {
	RunID       string
	Epoch       int64
	ObservedUTC string
}

// RenewLease records liveness, not semantic progress. Expired tokens cannot be
// revived, and replaying a receipt does not extend the deadline again.
func (r Root) RenewLease(ctx context.Context, c RenewLeaseCommand) (LeaseReceipt, error) {
	var receipt LeaseReceipt
	if r.store == nil {
		return receipt, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return receipt, err
	}
	digest := commandDigest("renew_lease", c)
	var deadline time.Time
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &receipt)
		if err != nil || found {
			return err
		}
		rt := &r.store.runtime
		if rt.epoch == 0 || c.Epoch != rt.epoch {
			return ErrStaleRun
		}
		now := rt.policy.Now()
		if old, ok := rt.deadlines[c.RunID]; !ok || !now.Before(old) {
			return ErrStaleRun
		}
		result, err := tx.ExecContext(ctx, `UPDATE flow_slots SET lease_observed_utc=? WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active' AND EXISTS(SELECT 1 FROM flow_runs WHERE project=? AND id=? AND state='running' AND epoch=? AND claim_token=?)`, now.UTC().Format(time.RFC3339Nano), c.Project, c.RunID, c.Epoch, c.ClaimToken, c.Project, c.RunID, c.Epoch, c.ClaimToken)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrStaleRun
		}
		receipt = LeaseReceipt{c.RunID, c.Epoch, now.UTC().Format(time.RFC3339Nano)}
		deadline = now.Add(rt.policy.LeaseDuration)
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.RunID, c.RunID, digest, receipt)
	})
	if err != nil {
		return LeaseReceipt{}, err
	}
	if !deadline.IsZero() {
		r.store.writer.Lock()
		r.store.runtime.deadlines[c.RunID] = deadline
		r.store.writer.Unlock()
	}
	return receipt, nil
}
