package flow

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrStaleRun = errors.New("stale_run")
var ErrRuntimeUnavailable = errors.New("runtime_unavailable")

// RuntimePolicy supplies the monotonic clock for retry delays.
type RuntimePolicy struct{ Now func() time.Time }
type runtimeState struct {
	initialized    bool
	policy         RuntimePolicy
	retries        map[string]time.Time
	liveExecutions map[ExecutionClaim]ExecutionResources
	liveOperations map[executionOperationIdentity]executionOperationLifetime
}

// Initialize runs after the OS directory lock and before admission opens.
// Process loss ends execution authority, never invents a result or settles effects.
func (r Root) Initialize(ctx context.Context, p RuntimePolicy) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if p.Now == nil {
		p.Now = time.Now
	}
	if err := r.store.write(ctx, func(tx *sql.Tx) error {
		if r.store.runtime.initialized {
			return ErrRuntimeUnavailable
		}
		return interruptExecutions(ctx, tx)
	}); err != nil {
		return err
	}
	r.store.writer.Lock()
	defer r.store.writer.Unlock()
	r.store.runtime = runtimeState{initialized: true, policy: p, retries: make(map[string]time.Time), liveExecutions: make(map[ExecutionClaim]ExecutionResources), liveOperations: make(map[executionOperationIdentity]executionOperationLifetime)}
	return nil
}
