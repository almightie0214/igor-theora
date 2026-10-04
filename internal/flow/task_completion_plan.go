package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// PlanTaskCompletionRecovery derives same-Start replacement from current work.
// It grants no authority until current Crew/Studio evidence is revalidated.
func (r Root) PlanTaskCompletionRecovery(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (out TaskCompletionRecoveryCommand, err error) {
	_, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		source, e := currentCompletionSource(ctx, tx, runtime.Snapshot.Bundle, task)
		if e != nil {
			return e
		}
		out, e = planCurrentTaskCompletion(ctx, tx, runtime.Snapshot.Bundle, task, source)
		return e
	})
	return out, err
}

func planCurrentTaskCompletion(ctx context.Context, tx *sql.Tx, b GoalBundle, task TaskID, source TaskCompletionRun) (TaskCompletionRecoveryCommand, error) {
	t := lineageTask(b, task)
	if source.WorkflowRun != t.Workflow.WorkflowRun || source.ResultDigest == ([32]byte{}) {
		return TaskCompletionRecoveryCommand{}, ErrStaleRun
	}
	start, scope, err := loadTaskCompletionStart(ctx, tx, b.Project, b.ID, task, t.Workflow.WorkflowRun)
	if err != nil {
		return TaskCompletionRecoveryCommand{}, err
	}
	intent, err := taskCompletionStartIntent(ctx, tx, start, b.ID, task)
	if err != nil {
		return TaskCompletionRecoveryCommand{}, err
	}
	if intent != TaskIntentDigest(b, t) {
		return TaskCompletionRecoveryCommand{}, ErrExecutionStartStale
	}
	c := TaskCompletionRecoveryCommand{Project: b.Project, Goal: b.ID, Task: task, PathReference: start.CommandID,
		ExpectedWorkflowRun: t.Workflow.WorkflowRun, IntentDigest: intent, ScopeRevision: scope.Revision,
		HoldGeneration: start.HoldGeneration, Stage: source.Stage}
	return newTaskCompletionRecoveryCommand(c, source.WorkUnit, source.Run, source.ResultDigest)
}

// A committed command is returned unchanged for lost-response lookup/replay.
// Otherwise the exact investigation source must still belong to current work.
func (r Root) PlanInvestigationTaskCompletionRecovery(ctx context.Context, source InvestigationSource) (out TaskCompletionRecoveryCommand, err error) {
	_, err = r.queryRuntime(ctx, source.Project, source.Goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var saved []byte
		e := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Kind') IN ('task_completion_restart','task_completion_continue') ORDER BY sequence DESC LIMIT 1`, source.Project, source.Run).Scan(&saved)
		if e == nil {
			var receipt TaskCompletionRecoveryReceipt
			if json.Unmarshal(saved, &receipt) != nil || receipt.Command.SourceRun != source.Run || receipt.Command.ResultDigest != source.ResultDigest {
				return ErrInvalidResult
			}
			out = receipt.Command
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		g := lineageTask(runtime.Snapshot.Bundle, source.Task).Workflow
		binding, _ := developmentBinding(g, source.WorkUnit)
		run, e := readCompletionSource(ctx, tx, source.Project, source.Run, binding.Stage)
		if e != nil {
			return e
		}
		if run.WorkUnit != source.WorkUnit || run.ResultDigest != source.ResultDigest {
			return ErrStaleRun
		}
		out, e = planCurrentTaskCompletion(ctx, tx, runtime.Snapshot.Bundle, source.Task, run)
		return e
	})
	return out, err
}
