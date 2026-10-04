package flow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

const taskCancellationPrincipal = "studio_account_selection"

type taskCancellationResult struct {
	settled    SettleReceipt
	stopped    ExecutionStopReceipt
	decision   failureDecision
	dispatches []ExecutionDispatch
	notify     bool
}

// SettleTaskCancellation atomically preserves a cancelled Run and installs its
// Task hold. The caller supplies current-claim evidence, never operator authority.
func (r Root) SettleTaskCancellation(ctx context.Context, c SettleCommand, reason string) (SettleReceipt, ExecutionStopReceipt, error) {
	var settled SettleReceipt
	var stopped ExecutionStopReceipt
	if r.store == nil {
		return settled, stopped, ErrRuntimeUnavailable
	}
	if c.Reason != "cancelled" || c.Outcome != "" || len(c.Outputs) != 0 || blank(reason) || !utf8.ValidString(reason) {
		return settled, stopped, ErrInvalidResult
	}
	if err := validateResultUTF8(c); err != nil {
		return settled, stopped, err
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return settled, stopped, err
	}
	if err := validateResultIdentity(c); err != nil {
		return settled, stopped, err
	}
	resultDigest := commandDigest("result", canonicalResult(c))
	stopCommandID := fmt.Sprintf("task-cancel-%x", resultDigest[:12])
	stopDigest := commandDigest("task_cancellation_stop", struct {
		Result [32]byte
		Reason string
	}{resultDigest, reason})
	var result taskCancellationResult
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = r.settleTaskCancellation(ctx, tx, c, reason, stopCommandID, resultDigest, stopDigest)
		return err
	})
	if err != nil {
		return SettleReceipt{}, ExecutionStopReceipt{}, err
	}
	r.store.writer.Lock()
	if result.decision.Delay > 0 {
		r.store.runtime.retries[c.RunID] = r.store.runtime.policy.Now().Add(result.decision.Delay)
	}
	r.store.writer.Unlock()
	if result.notify {
		r.notifyExecutionStop(ExecutionStopEvent{Target: result.stopped.Target, Generation: result.stopped.Generation, Dispatches: result.dispatches})
	}
	return result.settled, result.stopped, nil
}

func (r Root) settleTaskCancellation(ctx context.Context, tx *sql.Tx, c SettleCommand, reason, stopID string, resultDigest, stopDigest [32]byte) (out taskCancellationResult, err error) {
	target, err := cancellationTarget(ctx, tx, c)
	if err != nil {
		return out, err
	}
	replayed, err := replayTaskCancellation(ctx, tx, c, stopID, resultDigest, stopDigest, &out)
	if err != nil || replayed {
		return out, err
	}
	scope, currentExecution, err := currentExecutionScope(ctx, tx, c.Project)
	if err != nil {
		return out, err
	}
	current, err := loadExecutionHold(ctx, tx, target)
	if err != nil {
		return out, err
	}
	out.dispatches, err = loadExecutionTargetDispatches(ctx, tx, target)
	if err != nil {
		return out, err
	}
	out.stopped, out.notify, err = persistTaskCancellationStop(ctx, tx, c, target, current, reason, stopID, stopDigest, out.dispatches)
	if err != nil {
		return out, err
	}
	var observation ExecutionObservationReceipt
	if err = r.store.observeExecution(ctx, tx, c, resultDigest, &observation); err != nil {
		return out, err
	}
	out.settled, out.decision, err = r.store.settleFreshResult(ctx, tx, c, nil, resultDigest)
	if err == nil && currentExecution && executionTargetOverlapsScope(target, scope.Members) {
		err = deactivateExecutionScope(ctx, tx, scope, "cancelled")
	}
	return out, err
}

func replayTaskCancellation(ctx context.Context, tx *sql.Tx, c SettleCommand, stopID string, resultDigest, stopDigest [32]byte, out *taskCancellationResult) (bool, error) {
	resultFound, err := replaySettlement(ctx, tx, c, resultDigest, &out.settled)
	if err != nil {
		return false, err
	}
	stopFound, err := loadCommandReceipt(ctx, tx, c.Project, stopID, stopDigest, &out.stopped)
	if err != nil {
		return false, err
	}
	if resultFound != stopFound {
		return false, ErrInvalidResult
	}
	return resultFound, nil
}

func persistTaskCancellationStop(ctx context.Context, tx *sql.Tx, c SettleCommand, target ExecutionTarget, current ExecutionStopReceipt, reason, stopID string, stopDigest [32]byte, dispatches []ExecutionDispatch) (ExecutionStopReceipt, bool, error) {
	if current.Active {
		err := persistCommand(ctx, tx, c.Project, stopID, c.RunID, c.RunID, stopDigest, current)
		return current, false, err
	}
	if current.Generation >= math.MaxInt64 {
		return ExecutionStopReceipt{}, false, ErrExecutionStartStale
	}
	runs, err := loadExecutionTargetRuns(ctx, tx, target)
	if err != nil {
		return ExecutionStopReceipt{}, false, err
	}
	stopped := ExecutionStopReceipt{Target: target, CommandID: stopID, Generation: current.Generation + 1, Active: true, Runs: runs, Principal: taskCancellationPrincipal, Reason: reason}
	stopped.Digest = commandDigest("execution_stop_snapshot", stopped)
	command := StopExecutionCommand{Target: target, CommandID: stopID, Reason: reason}
	return stopped, true, persistExecutionStop(ctx, tx, command, stopDigest, stopped, dispatches)
}

func cancellationTarget(ctx context.Context, tx *sql.Tx, c SettleCommand) (ExecutionTarget, error) {
	target := ExecutionTarget{Kind: TargetTask, Project: c.Project}
	err := tx.QueryRowContext(ctx, `SELECT t.goal_id,t.id FROM flow_execution_records r JOIN flow_tasks t ON t.project=r.project AND t.workflow_id=r.workflow_id WHERE r.project=? AND r.id=?`, c.Project, c.RunID).Scan(&target.Goal, &target.Task)
	if errors.Is(err, sql.ErrNoRows) {
		return target, ErrStaleRun
	}
	return target, err
}
