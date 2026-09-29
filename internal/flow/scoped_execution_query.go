package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type ExecutionTargetsQuery struct {
	Control    ExecutionControlReceipt
	Scope      ExecutionScopeReceipt
	Lifecycles map[ScopeTaskRef]TaskLifecycle
	Runs       []ExecutionTargetRun
	Targets    []ExecutionTargetQuery
}

type ExecutionTargetRun struct {
	Ref              ScopeTaskRef
	Run              string
	Class            string
	Reason           string
	EffectState      string
	CheckpointDigest [32]byte
	AgentRun         string
	ManifestDigest   [32]byte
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
	return r.QueryExecutionTargetsWithContinuations(ctx, caller, project, targets, nil)
}

func (r Root) QueryExecutionTargetsWithContinuations(ctx context.Context, caller ExecutionPolicyCaller, project ProjectKey, targets []ExecutionTarget, continuations map[string]ContinuationReceipt) (out ExecutionTargetsQuery, err error) {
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
	return readExecutionTargets(ctx, tx, project, targets, continuations)
}

func readExecutionTargets(ctx context.Context, tx *sql.Tx, project ProjectKey, targets []ExecutionTarget, continuations map[string]ContinuationReceipt) (ExecutionTargetsQuery, error) {
	var out ExecutionTargetsQuery
	var err error
	out.Control, err = loadExecutionControl(ctx, tx, project)
	if err != nil {
		return out, err
	}
	var current bool
	out.Scope, current, err = currentExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	if !current {
		out.Scope.Active = false
		out.Scope.Members = nil
	}
	out.Runs, err = loadExecutionTargetRunsEvidence(ctx, tx, project)
	if err != nil {
		return out, err
	}
	goals, err := loadTaskListGoals(ctx, tx, project)
	if err != nil {
		return out, err
	}
	out.Lifecycles, err = loadTaskLifecycles(ctx, tx, project, goals)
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
		item := ExecutionTargetQuery{Target: target, Hold: holds[target], Blockers: effectiveExecutionHolds(target, holds), ScopeRevision: out.Scope.Revision}
		item.Action, item.Reason, item.Through = executionTargetAction(target, out.Scope.Active, out.Scope.Members, out.Lifecycles, out.Runs, continuations)
		out.Targets = append(out.Targets, item)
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
			item.AgentRun, item.ManifestDigest = result.AgentRun, result.ManifestDigest
			if len(result.Checkpoint) != 0 {
				item.CheckpointDigest = sha256.Sum256(result.Checkpoint)
			}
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
