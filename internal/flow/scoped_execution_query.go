package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type ExecutionTargetsQuery struct {
	Control      ExecutionControlReceipt
	Scope        ExecutionScopeReceipt
	ExistingRuns []ScopeExistingRun
	Runs         []ExecutionTargetRun
	Targets      []ExecutionTargetQuery
}

type ExecutionTargetRun struct {
	Ref         ScopeTaskRef
	Run         string
	Class       string
	Reason      string
	EffectState string
}

func (r Root) LookupExecutionStart(ctx context.Context, caller ExecutionPolicyCaller, command StartExecutionCommand) (out ExecutionStartReceipt, found bool, err error) {
	_, command, digest, err := prepareStartExecutionCommand(caller, command)
	if err != nil {
		return out, false, err
	}
	if r.store == nil {
		return out, false, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		var loadErr error
		found, loadErr = loadCommandReceipt(ctx, tx, command.Target.Project, command.CommandID, digest, &out)
		return loadErr
	})
	return out, found, err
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
	out.Runs, err = loadExecutionTargetRunsEvidence(ctx, tx, project)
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

func loadExecutionTargetRunsEvidence(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]ExecutionTargetRun, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.goal_id,t.id,r.id,r.result FROM flow_runs r
 JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 WHERE r.project=? AND r.id=(SELECT latest.id FROM flow_runs latest WHERE latest.project=r.project AND latest.graph_id=r.graph_id AND latest.node_id=r.node_id ORDER BY latest.graph_revision DESC,latest.ordinal DESC LIMIT 1)
 ORDER BY t.goal_id,t.id,r.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutionTargetRun
	for rows.Next() {
		var item ExecutionTargetRun
		var raw []byte
		if err = rows.Scan(&item.Ref.Goal, &item.Ref.Task, &item.Run, &raw); err != nil {
			return nil, err
		}
		if len(raw) != 0 {
			var result SettleCommand
			if err = json.Unmarshal(raw, &result); err != nil {
				return nil, err
			}
			item.Class, item.Reason, item.EffectState = result.Class, result.Reason, result.EffectState
		}
		out = append(out, item)
	}
	return out, rows.Err()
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
