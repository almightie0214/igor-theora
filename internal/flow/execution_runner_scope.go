package flow

import (
	"context"
	"database/sql"
)

func (r *ExecutionRunner) handleWake() {
	r.stopTimer()
	r.drainResults()
	scope, current, err := r.currentExecution()
	if err != nil {
		r.report(err)
		return
	}
	retryAcceptance, err := r.replay(current)
	if err != nil {
		r.report(err)
		if current {
			r.report(r.finishExecution(scope, "replay_failed"))
		}
		return
	}
	if !current {
		return
	}
	delay, more, err := r.dispatchPage()
	r.report(err)
	if retryAcceptance || err != nil {
		r.report(r.finishExecution(scope, "preparation_failed"))
		return
	}
	if more {
		r.Wake()
	}
	if !more && delay == 0 && err == nil && !r.hasDispatches() {
		r.report(r.finishExecution(scope, "quiescent"))
	}
	r.scheduleWake(delay)
}

func (r *ExecutionRunner) currentExecution() (scope ExecutionScopeReceipt, current bool, err error) {
	err = r.root.store.write(r.ctx, func(tx *sql.Tx) error {
		scope, current, err = currentExecutionScope(r.ctx, tx, r.project)
		return err
	})
	return scope, current, err
}

func (r *ExecutionRunner) finishExecution(scope ExecutionScopeReceipt, reason string) error {
	ctx := context.WithoutCancel(r.ctx)
	return r.root.store.write(ctx, func(tx *sql.Tx) error {
		return deactivateExecutionScope(ctx, tx, scope, reason)
	})
}

func (r *ExecutionRunner) hasDispatches() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.dispatch) != 0
}
