package flow

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"unicode/utf8"
)

func (r Root) StopExecution(ctx context.Context, caller ExecutionControlCaller, command StopExecutionCommand) (out ExecutionStopReceipt, err error) {
	command.Target, err = command.Target.canonical()
	if err != nil {
		return out, err
	}
	if err = caller.validate(command.Target.Project); err != nil {
		return out, err
	}
	if err = validateCommandIdentity(command.Target.Project, command.CommandID); err != nil {
		return out, err
	}
	if blank(command.Reason) || !utf8.ValidString(command.Reason) {
		return out, invalid(InvalidPolicy, "execution_stop.reason", "operator reason required")
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	digest := commandDigest("stop_execution", struct {
		Principal string
		Command   StopExecutionCommand
	}{caller.Principal, command})
	var dispatches []ExecutionDispatch
	r.store.admission.Lock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		return r.stopExecution(ctx, tx, caller, command, digest, &out, &dispatches)
	})
	r.store.admission.Unlock()
	if err != nil {
		return ExecutionStopReceipt{}, err
	}
	r.notifyExecutionStop(ExecutionStopEvent{Target: out.Target, Generation: out.Generation, Dispatches: dispatches})
	return out, nil
}

func (r Root) stopExecution(ctx context.Context, tx *sql.Tx, caller ExecutionControlCaller, command StopExecutionCommand, digest [32]byte, out *ExecutionStopReceipt, dispatches *[]ExecutionDispatch) error {
	found, err := loadCommandReceipt(ctx, tx, command.Target.Project, command.CommandID, digest, out)
	if err != nil {
		return err
	}
	if found {
		return replayExecutionStop(ctx, tx, command.Target, *out, dispatches)
	}
	// Stop retires stored intent; it does not require permission to issue new claims.
	scope, err := loadExecutionScope(ctx, tx, command.Target.Project)
	if err != nil {
		return err
	}
	if !scope.Active || scope.Epoch == 0 {
		return ErrExecutionStartStale
	}
	if !executionTargetOverlapsScope(command.Target, scope.Members) {
		return ErrNotFound
	}
	return persistCurrentExecutionStop(ctx, tx, caller, command, digest, scope, out, dispatches)
}

func replayExecutionStop(ctx context.Context, tx *sql.Tx, target ExecutionTarget, receipt ExecutionStopReceipt, dispatches *[]ExecutionDispatch) error {
	current, err := loadExecutionHold(ctx, tx, target)
	if err != nil || !current.Active || current.Generation != receipt.Generation {
		return err
	}
	*dispatches, err = loadExecutionTargetDispatches(ctx, tx, target)
	return err
}

func persistCurrentExecutionStop(ctx context.Context, tx *sql.Tx, caller ExecutionControlCaller, command StopExecutionCommand, digest [32]byte, scope ExecutionScopeReceipt, out *ExecutionStopReceipt, dispatches *[]ExecutionDispatch) error {
	exists, err := executionTargetExists(ctx, tx, command.Target)
	if err != nil || !exists {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	current, err := loadExecutionHold(ctx, tx, command.Target)
	if err != nil {
		return err
	}
	if current.Generation != command.ExpectedGeneration || current.Generation >= math.MaxInt64 {
		return ErrExecutionStartStale
	}
	*dispatches, err = loadExecutionTargetDispatches(ctx, tx, command.Target)
	if err != nil {
		return err
	}
	*out = ExecutionStopReceipt{Target: command.Target, CommandID: command.CommandID, Generation: current.Generation + 1, Active: true, Runs: current.Runs, Principal: caller.Principal, AuthorityRevision: caller.AuthorityRevision, Reason: command.Reason}
	if len(out.Runs) == 0 {
		out.Runs, err = loadExecutionTargetRuns(ctx, tx, command.Target)
		if err != nil {
			return err
		}
	}
	out.Digest = commandDigest("execution_stop_snapshot", *out)
	if err = persistExecutionStop(ctx, tx, command, digest, *out, *dispatches); err != nil {
		return err
	}
	// The scope was loaded and validated in this same owner transaction.
	scope.Active, scope.EndReason = false, "stopped"
	scope.Revision++
	return persistExecutionScope(ctx, tx, scope)
}

func executionTargetOverlapsScope(target ExecutionTarget, members []ScopeTaskRef) bool {
	return slices.ContainsFunc(members, func(ref ScopeTaskRef) bool { return targetIncludes(target, ref) })
}
