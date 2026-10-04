package flow

import (
	"context"
	"database/sql"
	"strings"
)

func processExecutionOperationID(id string) bool {
	return strings.HasPrefix(id, "process-") || id == "gate"
}

// ValidateExecutionProcessAvailable observes the same blockers as reservation.
// A dispatch recheck exempts only its exact active operation, never its siblings.
func (r Root) ValidateExecutionProcessAvailable(ctx context.Context, q ExecutionRequest, id, key string) error {
	if !processExecutionOperationID(id) {
		return ErrOperationProtected
	}
	return r.validateExecutionOperationAvailable(ctx, q, id, key)
}

func (r Root) validateExecutionOperationAvailable(ctx context.Context, q ExecutionRequest, id, key string) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := r.store.validateOperationClaim(ctx, tx, q); err != nil {
			return err
		}
		return r.store.executionOperationAvailable(ctx, tx, q, id, key)
	})
}
