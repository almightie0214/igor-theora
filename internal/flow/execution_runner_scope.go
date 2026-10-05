package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

func (r *ExecutionRunner) handleWake() {
	release, admitted := r.beginActivity()
	if !admitted {
		return
	}
	defer release()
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
		// A storage or reconciliation error does not withdraw the accepted Start.
		// Existing owner wakes retry it after the underlying failure is resolved.
		return
	}
	if !current {
		return
	}
	delay, more, err := r.dispatchPage()
	r.report(err)
	if retryAcceptance || err != nil {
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
	// Scheduler shutdown is not an operator Stop or an owner failure.
	// Keep cancellation attached so it cannot commit a scope deactivation.
	ctx := r.ctx
	return r.root.store.write(ctx, func(tx *sql.Tx) error {
		if reason == "quiescent" {
			// Paused admission is not completed work. Check beside the scope
			// update so a concurrent Pause cannot withdraw the accepted Start.
			if paused, err := executionPauseAdmission(ctx, tx, scope.Project); err != nil || paused != "" {
				return err
			}
			paths, err := pendingExecutionStartRecoveryPaths(ctx, tx, scope)
			if err != nil || len(paths) != 0 {
				return err
			}
			pending, err := pendingInvestigationDisposition(ctx, tx, scope)
			if err != nil || pending {
				return err
			}
		}
		return deactivateExecutionScope(ctx, tx, scope, reason)
	})
}

// A settled stop still belongs to this Start while its current owner judgment
// is pending. No runnable work between settlement and notification is expected.
func pendingInvestigationDisposition(ctx context.Context, tx *sql.Tx, scope ExecutionScopeReceipt) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_investigations WHERE project=? AND (decision IS NULL OR json_extract(decision,'$.Action') IN ('observe','revise_plan'))`, scope.Project)
	if err != nil {
		return false, err
	}
	var sources []InvestigationSource
	for rows.Next() {
		var raw []byte
		var source InvestigationSource
		if err = rows.Scan(&raw); err == nil {
			err = json.Unmarshal(raw, &source)
		}
		if err != nil {
			rows.Close()
			return false, err
		}
		sources = append(sources, source)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	for _, source := range sources {
		if !slices.Contains(scope.Members, ScopeTaskRef{Goal: source.Goal, Task: source.Task}) {
			continue
		}
		snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: scope.Project, Goal: source.Goal})
		if err != nil {
			return false, err
		}
		workflow := lineageTask(snapshot.Bundle, source.Task).Workflow
		if err = investigationSourceCurrent(ctx, tx, source, workflow); err == nil {
			err = investigationPolicy(ctx, tx, source, snapshot.Bundle, workflow)
		}
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, ErrInvestigation) && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	return false, nil
}

func (r *ExecutionRunner) hasDispatches() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.dispatch) != 0
}
