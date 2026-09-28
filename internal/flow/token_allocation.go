package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

const tokenAllocationSchema = `
CREATE TABLE IF NOT EXISTS flow_token_allocations (
 project TEXT NOT NULL, account TEXT NOT NULL, position INTEGER NOT NULL,
 event TEXT NOT NULL, request BLOB NOT NULL, receipt BLOB NOT NULL, run_id TEXT NOT NULL,
 PRIMARY KEY(project,account,position), UNIQUE(project,event)
);
CREATE TRIGGER IF NOT EXISTS flow_token_allocations_no_update BEFORE UPDATE ON flow_token_allocations BEGIN SELECT RAISE(ABORT,'immutable token allocation'); END;
CREATE TRIGGER IF NOT EXISTS flow_token_allocations_no_delete BEFORE DELETE ON flow_token_allocations BEGIN SELECT RAISE(ABORT,'immutable token allocation'); END;
`

// TokenAllocation reads an append-only local allowance. Policy is supplied by
// trusted server configuration, never a worker Tool or a model response.
func (r Root) TokenAllocation(ctx context.Context, q ExecutionRequest, account string, policy budgetplan.Policy) (out budgetplan.Allocation, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if account == "" {
		return out, budgetplan.ErrInvalid
	}
	if err = policy.Validate(); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.tokenAllocationClaim(ctx, tx, q); err != nil {
			return err
		}
		var err error
		out, err = loadTokenAllocation(ctx, tx, q.Project, account, policy)
		return err
	})
	return
}

// AllocateTokens is the sole allowance writer. Studio holds its accounting
// fence while submitting the freshly rechecked observation. Flow independently
// authenticates the live claim and atomically checks the allocation position.
// The receipt is durable before returning, including zero-grant decisions.
func (r Root) AllocateTokens(ctx context.Context, q ExecutionRequest, request budgetplan.Request, assessment budgetplan.Assessment, guard func(func() error) error) (out budgetplan.Grant, err error) {
	if r.store == nil || guard == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = request.Allocation.Policy.Validate(); err != nil {
		return out, err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = guard(func() error {
		return r.store.write(ctx, func(tx *sql.Tx) error {
			if err := r.tokenAllocationClaim(ctx, tx, q); err != nil {
				return err
			}
			found, err := replayTokenGrant(ctx, tx, q.Project, request, assessment, &out)
			if err != nil || found {
				return err
			}
			current, err := loadTokenAllocation(ctx, tx, q.Project, request.Observation.Account, request.Allocation.Policy)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(current, request.Allocation) {
				return budgetplan.ErrStale
			}
			out, err = budgetplan.Decide(request, assessment)
			if err != nil {
				return err
			}
			raw, _ := json.Marshal(request)
			receipt, _ := json.Marshal(out)
			_, err = tx.ExecContext(ctx, `INSERT INTO flow_token_allocations VALUES(?,?,?,?,?,?,?)`, q.Project, request.Observation.Account, out.Allocation.Position, request.ID, raw, receipt, q.RunID)
			return err
		})
	})
	return
}

func (r Root) tokenAllocationClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	if r.store.runtime.epoch == 0 || r.store.runtime.epoch != q.Epoch {
		return ErrStaleRun
	}
	if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	return r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken})
}

func loadTokenAllocation(ctx context.Context, tx *sql.Tx, project ProjectKey, account string, policy budgetplan.Policy) (out budgetplan.Allocation, err error) {
	out.Policy = policy
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT receipt FROM flow_token_allocations WHERE project=? AND account=? ORDER BY position DESC LIMIT 1`, project, account).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var grant budgetplan.Grant
	if err = json.Unmarshal(raw, &grant); err != nil {
		return out, err
	}
	if !reflect.DeepEqual(grant.Allocation.Policy, policy) {
		return out, budgetplan.ErrInvalid
	}
	return grant.Allocation, nil
}

func replayTokenGrant(ctx context.Context, tx *sql.Tx, project ProjectKey, request budgetplan.Request, assessment budgetplan.Assessment, out *budgetplan.Grant) (bool, error) {
	var original, receipt []byte
	err := tx.QueryRowContext(ctx, `SELECT request,receipt FROM flow_token_allocations WHERE project=? AND event=?`, project, request.ID).Scan(&original, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	raw, _ := json.Marshal(request)
	if string(raw) != string(original) {
		return false, budgetplan.ErrStale
	}
	if err := json.Unmarshal(receipt, out); err != nil {
		return false, err
	}
	if !reflect.DeepEqual(out.Assessment, assessment) {
		return false, budgetplan.ErrStale
	}
	return true, nil
}
