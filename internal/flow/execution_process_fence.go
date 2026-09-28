package flow

import (
	"context"
	"database/sql"
	"strings"
)

func processExecutionOperationID(id string) bool {
	return strings.HasPrefix(id, "process-") || id == "gate"
}

// ValidateExecutionProcessAvailable protects unknown external effects even when
// confirmed process-tree exit released local files. An active reservation from
// this exact claim is its current dispatch, whose later authorization rechecks
// this guard; local reservation serialization prevents concurrent dispatch.
func (r Root) ValidateExecutionProcessAvailable(ctx context.Context, q ExecutionRequest, key string) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
			return err
		}
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		return validateExecutionProcessAvailable(ctx, tx, q, key)
	})
}

func validateExecutionProcessAvailable(ctx context.Context, tx *sql.Tx, q ExecutionRequest, key string) error {
	var protected bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_operations
 WHERE effect_key=? AND state!='settled' AND (operation_id LIKE 'process-%' OR operation_id='gate')
 AND NOT (state='active' AND claim=?))`, key, canonicalJSON(q)).Scan(&protected)
	if err != nil {
		return err
	}
	if protected {
		return ErrOperationProtected
	}
	return nil
}
