package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
)

// This is a projection of the authoritative claim and settlement, never a
// second execution lifecycle. Existing history is not backfilled on opening.
const currentExecutionSchema = `
CREATE TABLE IF NOT EXISTS flow_current_execution (
 project TEXT NOT NULL, task_id TEXT NOT NULL, run_id TEXT,
 summary BLOB NOT NULL,
 PRIMARY KEY(project,task_id),
 FOREIGN KEY(project,task_id) REFERENCES flow_tasks(project,id),
 FOREIGN KEY(project,run_id) REFERENCES flow_executions(project,id)
);
CREATE INDEX IF NOT EXISTS flow_current_execution_run ON flow_current_execution(project,run_id);
CREATE INDEX IF NOT EXISTS flow_current_pending_operations ON flow_execution_operations(project,run_id) WHERE state!='settled';
`

func persistCurrentExecution(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_current_execution(project,task_id,run_id,summary) VALUES(?,?,?,?)
 ON CONFLICT(project,task_id) DO UPDATE SET run_id=excluded.run_id,summary=excluded.summary`, q.Project, q.Task, q.RunID, canonicalJSON(ExecutionTargetRun{}))
	return err
}

func persistCurrentResult(ctx context.Context, tx *sql.Tx, c SettleCommand) error {
	summary := ExecutionTargetRun{Class: c.Class, Reason: c.Reason, EffectState: c.EffectState, AgentRun: c.AgentRun, ManifestDigest: c.ManifestDigest}
	if len(c.Checkpoint) != 0 {
		summary.CheckpointDigest = sha256.Sum256(c.Checkpoint)
	}
	_, err := tx.ExecContext(ctx, `UPDATE flow_current_execution SET summary=? WHERE project=? AND run_id=?`, canonicalJSON(summary), c.Project, c.RunID)
	return err
}

// Indexed Task -> current Run lookup. It never reads a result, checkpoint body,
// graph definition, artifact, prior attempt or continuation candidate.
const currentExecutionQuery = `SELECT t.goal_id,t.id,t.state,COALESCE(c.run_id,''),COALESCE(c.summary,'{}'),
 COALESCE((SELECT state FROM flow_execution_records exact WHERE exact.project=r.project AND exact.id=r.id),''),COALESCE(l.epoch,o.epoch,r.epoch,0),COALESCE(l.state,''),COALESCE(r.work_unit,''),
 COALESCE(w.id,''),COALESCE(w.last_checkpoint,''),COALESCE(u.meaning,''),
 COALESCE((SELECT MAX(held.epoch) FROM flow_work_progress active JOIN flow_claims held ON held.project=active.project AND held.run_id=active.current_execution WHERE active.project=t.project AND active.workflow_id=t.workflow_id AND active.state='running' AND held.state='active'),0),
 EXISTS(SELECT 1 FROM flow_execution_operations pending INDEXED BY flow_current_pending_operations JOIN flow_executions source ON source.project=pending.project AND source.id=pending.run_id WHERE pending.project=t.project AND pending.state!='settled' AND source.workflow_id=t.workflow_id)
 FROM flow_tasks t LEFT JOIN flow_current_execution c ON c.project=t.project AND c.task_id=t.id
 AND EXISTS(SELECT 1 FROM flow_executions current_run WHERE current_run.project=c.project AND current_run.id=c.run_id AND current_run.workflow_id=t.workflow_id)
 LEFT JOIN flow_executions r ON r.project=c.project AND r.id=c.run_id
 LEFT JOIN flow_claims l ON l.project=r.project AND l.run_id=r.id
 LEFT JOIN flow_execution_observations o ON o.project=r.project AND o.run_id=r.id
 LEFT JOIN flow_current_workflows cw ON cw.project=t.project AND cw.task_id=t.id
 LEFT JOIN flow_workflows w ON w.project=cw.project AND w.id=cw.workflow_id
 LEFT JOIN flow_completion_checkpoints cp ON cp.project=w.project AND cp.id=w.last_checkpoint
 LEFT JOIN flow_work_units u ON u.project=cp.project AND u.workflow_id=cp.workflow_id AND u.id=cp.work_unit
 WHERE t.project=? AND t.workflow_id IS NOT NULL ORDER BY t.goal_id,t.id`

func loadCurrentExecutions(ctx context.Context, tx *sql.Tx, project ProjectKey, scope ExecutionScopeReceipt) ([]ExecutionTargetRun, map[ScopeTaskRef]TaskLifecycle, error) {
	rows, err := tx.QueryContext(ctx, currentExecutionQuery, project)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	members := make(map[ScopeTaskRef]bool, len(scope.Members))
	for _, ref := range scope.Members {
		members[ref] = scope.Active
	}
	var runs []ExecutionTargetRun
	lifecycles := make(map[ScopeTaskRef]TaskLifecycle)
	for rows.Next() {
		var ref ScopeTaskRef
		var taskState TaskState
		var run, state, slot string
		var node WorkID
		var epoch int64
		var activeEpoch int64
		var unsettled bool
		var raw []byte
		var workflow, checkpoint, completedWork string
		if err := rows.Scan(&ref.Goal, &ref.Task, &taskState, &run, &raw, &state, &epoch, &slot, &node, &workflow, &checkpoint, &completedWork, &activeEpoch, &unsettled); err != nil {
			return nil, nil, err
		}
		item := ExecutionTargetRun{}
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &item); err != nil {
				return nil, nil, err
			}
		} else {
			item.Diagnostic = "current_state_unavailable"
		}
		item.Ref, item.Run, item.State, item.WorkUnit = ref, run, state, node
		item.WorkflowRun, item.LastCheckpoint = workflow, checkpoint
		item.LastCompletedWork = completedWork
		if unsettled {
			item.EffectState = "unknown"
		}
		runs = append(runs, item)
		lifecycles[ref] = taskLifecycle(taskState, members[ref] && activeEpoch != 0 && activeEpoch == scope.Epoch)
	}
	return runs, lifecycles, rows.Err()
}

func currentExecutionTargets(project ProjectKey, runs []ExecutionTargetRun) []ExecutionTarget {
	targets := []ExecutionTarget{{Kind: TargetProject, Project: project}}
	seen := make(map[GoalID]bool)
	for _, run := range runs {
		if !seen[run.Ref.Goal] {
			targets = append(targets, ExecutionTarget{Kind: TargetGoal, Project: project, Goal: run.Ref.Goal})
			seen[run.Ref.Goal] = true
		}
		targets = append(targets, ExecutionTarget{Kind: TargetTask, Project: project, Goal: run.Ref.Goal, Task: run.Ref.Task})
	}
	return targets
}
