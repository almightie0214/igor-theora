package flow

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"unicode/utf8"
)

const taskCancellationPrincipal = "studio_account_selection"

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
	var decision failureDecision
	var dispatches []ExecutionDispatch
	notify := false

	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		target, err := cancellationTarget(ctx, tx, c)
		if err != nil {
			return err
		}
		stopCommand := StopExecutionCommand{Target: target, CommandID: stopCommandID, Reason: reason}
		resultFound, err := replaySettlement(ctx, tx, c, resultDigest, &settled)
		if err != nil {
			return err
		}
		stopFound, err := loadCommandReceipt(ctx, tx, c.Project, stopCommandID, stopDigest, &stopped)
		if err != nil {
			return err
		}
		if resultFound || stopFound {
			if !resultFound || !stopFound {
				return ErrInvalidResult
			}
			return nil
		}
		current, err := loadExecutionHold(ctx, tx, target)
		if err != nil {
			return err
		}
		dispatches, err = loadExecutionTargetDispatches(ctx, tx, target)
		if err != nil {
			return err
		}
		runs := current.Runs
		if !current.Active {
			if current.Generation >= math.MaxInt64 {
				return ErrExecutionStartStale
			}
			runs, err = loadExecutionTargetRuns(ctx, tx, target)
			if err != nil {
				return err
			}
		}
		if current.Active {
			stopped = current
			if err = persistCommand(ctx, tx, c.Project, stopCommandID, c.RunID, c.RunID, stopDigest, stopped); err != nil {
				return err
			}
		} else {
			stopped = ExecutionStopReceipt{Target: target, CommandID: stopCommandID, Generation: current.Generation + 1, Active: true, Runs: runs, Principal: taskCancellationPrincipal, Reason: reason}
			stopped.Digest = commandDigest("execution_stop_snapshot", stopped)
			notify = true
			if err = persistExecutionStop(ctx, tx, stopCommand, stopDigest, stopped, dispatches); err != nil {
				return err
			}
		}
		settled, decision, err = r.store.settleFreshResult(ctx, tx, c, nil, resultDigest)
		return err
	})
	if err != nil {
		return SettleReceipt{}, ExecutionStopReceipt{}, err
	}
	r.store.writer.Lock()
	delete(r.store.runtime.deadlines, c.RunID)
	if decision.Delay > 0 {
		r.store.runtime.retries[c.RunID] = r.store.runtime.policy.Now().Add(decision.Delay)
	}
	r.store.writer.Unlock()
	if notify {
		r.notifyExecutionStop(ExecutionStopEvent{Target: stopped.Target, Generation: stopped.Generation, Dispatches: dispatches})
	}
	return settled, stopped, nil
}

func cancellationTarget(ctx context.Context, tx *sql.Tx, c SettleCommand) (ExecutionTarget, error) {
	target := ExecutionTarget{Kind: TargetTask, Project: c.Project}
	err := tx.QueryRowContext(ctx, `SELECT t.goal_id,t.id FROM flow_runs r JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id WHERE r.project=? AND r.id=?`, c.Project, c.RunID).Scan(&target.Goal, &target.Task)
	return target, err
}
