package flow

import (
	"context"
	"database/sql"
	"errors"
)

type ExecutionTargetsQuery struct {
	Control      ExecutionControlReceipt
	Scope        ExecutionScopeReceipt
	ExistingRuns []ScopeExistingRun
	Targets      []ExecutionTargetQuery
}

// QueryExecutionTargets returns one Project snapshot for trusted projections.
// It does not infer readiness or grant execution authority.
func (r Root) QueryExecutionTargets(ctx context.Context, caller ExecutionPolicyCaller, project ProjectKey, targets []ExecutionTarget) (out ExecutionTargetsQuery, err error) {
	if err = caller.validate(project); err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	return readExecutionTargets(ctx, tx, project, targets)
}

func readExecutionTargets(ctx context.Context, tx *sql.Tx, project ProjectKey, targets []ExecutionTarget) (ExecutionTargetsQuery, error) {
	var out ExecutionTargetsQuery
	var err error
	out.Control, err = loadExecutionControl(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.Scope, err = loadExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.ExistingRuns, err = loadScopeExistingRuns(ctx, tx, project)
	if err != nil {
		return out, err
	}
	holds, err := loadProjectExecutionHolds(ctx, tx, project)
	if err != nil {
		return out, err
	}
	for _, target := range targets {
		target, err = target.canonical()
		if err != nil || target.Project != project {
			return ExecutionTargetsQuery{}, invalid(InvalidScope, "execution_target", "target must belong to the queried Project")
		}
		out.Targets = append(out.Targets, ExecutionTargetQuery{Target: target, Hold: holds[target], Blockers: effectiveExecutionHolds(target, holds), ScopeRevision: out.Scope.Revision})
	}
	return out, nil
}

func effectiveExecutionHolds(target ExecutionTarget, holds map[ExecutionTarget]ExecutionStopReceipt) []ExecutionTarget {
	var blockers []ExecutionTarget
	for _, candidate := range executionTargetAncestors(target) {
		if holds[candidate].Active {
			blockers = append(blockers, candidate)
		}
	}
	return blockers
}
