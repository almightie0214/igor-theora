package flow

import (
	"context"
	"database/sql"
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
	WorkflowRun       string `json:",omitempty"`
	LastCheckpoint    string `json:",omitempty"`
	LastCompletedWork string `json:",omitempty"`
	Diagnostic        string `json:",omitempty"`
	State             string
	WorkUnit          WorkID
	Ref               ScopeTaskRef
	Run               string
	Class             string
	Reason            string
	EffectState       string
	CheckpointDigest  [32]byte
	AgentRun          string
	ManifestDigest    [32]byte
}

func (r Root) LookupExecutionStart(ctx context.Context, caller ExecutionControlCaller, command StartExecutionCommand) (out ExecutionStartReceipt, found bool, err error) {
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
func (r Root) QueryExecutionTargets(ctx context.Context, caller ExecutionControlCaller, project ProjectKey, targets []ExecutionTarget) (out ExecutionTargetsQuery, err error) {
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
	var current bool
	out.Scope, current, err = currentExecutionScope(ctx, tx, project)
	if err != nil {
		return out, err
	}
	if !current {
		out.Scope.Active = false
		out.Scope.Members = nil
	}
	out.Runs, out.Lifecycles, err = loadCurrentExecutions(ctx, tx, project, out.Scope)
	if err != nil {
		return out, err
	}
	if targets == nil {
		targets = currentExecutionTargets(project, out.Runs)
	}
	holds, err := loadProjectExecutionHolds(ctx, tx, project)
	if err != nil {
		return out, err
	}
	inventory, err := loadScopeGoalInventory(ctx, tx, project)
	if err != nil {
		return out, err
	}
	for _, target := range targets {
		target, err = target.canonical()
		if err != nil || target.Project != project {
			return ExecutionTargetsQuery{}, invalid(InvalidScope, "execution_target", "target must belong to the queried Project")
		}
		item := ExecutionTargetQuery{Target: target, Hold: holds[target], Blockers: effectiveExecutionHolds(target, holds), ScopeRevision: out.Scope.Revision}
		for _, graph := range inventory {
			if target.Kind == TargetProject || graph.Goal == target.Goal {
				item.Graphs = append(item.Graphs, graph)
			}
		}
		item.Graphs = sortValues(item.Graphs)
		item.Action, item.Reason, item.Through = executionTargetAction(target, out.Scope.Active, out.Scope.Members, out.Lifecycles, out.Runs)
		out.Targets = append(out.Targets, item)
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
