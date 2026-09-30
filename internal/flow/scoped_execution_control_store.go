package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

func loadExecutionHold(ctx context.Context, tx *sql.Tx, target ExecutionTarget) (ExecutionStopReceipt, error) {
	target, err := target.canonical()
	if err != nil {
		return ExecutionStopReceipt{}, err
	}
	out := ExecutionStopReceipt{Target: target}
	var raw []byte
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT active,stop_receipt FROM flow_execution_holds
 WHERE project=? AND kind=? AND goal_id=? AND task_id=?`, target.Project, target.Kind, target.Goal, target.Task).Scan(&active, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return decodeExecutionHold(target, active, raw)
}

func decodeExecutionHold(target ExecutionTarget, active bool, raw []byte) (ExecutionStopReceipt, error) {
	var out ExecutionStopReceipt
	if err := json.Unmarshal(raw, &out); err != nil {
		return ExecutionStopReceipt{}, err
	}
	digest := out.Digest
	out.Digest = [32]byte{}
	expected := commandDigest("execution_stop_snapshot", out)
	out.Digest = digest
	if out.Target != target || out.Generation == 0 || !out.Active || digest != expected {
		return ExecutionStopReceipt{}, &IntegrityError{Detail: "execution hold identity or digest mismatch"}
	}
	out.Active = active
	return out, nil
}

func loadProjectExecutionHolds(ctx context.Context, tx *sql.Tx, project ProjectKey) (map[ExecutionTarget]ExecutionStopReceipt, error) {
	return loadExecutionHolds(ctx, tx, project, false)
}

func loadActiveExecutionHolds(ctx context.Context, tx *sql.Tx, project ProjectKey) (map[ExecutionTarget]ExecutionStopReceipt, error) {
	return loadExecutionHolds(ctx, tx, project, true)
}

func loadExecutionHolds(ctx context.Context, tx *sql.Tx, project ProjectKey, activeOnly bool) (map[ExecutionTarget]ExecutionStopReceipt, error) {
	query := `SELECT kind,goal_id,task_id,active,stop_receipt FROM flow_execution_holds WHERE project=?`
	if activeOnly {
		query += ` AND active=1`
	}
	rows, err := tx.QueryContext(ctx, query, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holds := make(map[ExecutionTarget]ExecutionStopReceipt)
	for rows.Next() {
		target := ExecutionTarget{Project: project}
		var active bool
		var raw []byte
		if err = rows.Scan(&target.Kind, &target.Goal, &target.Task, &active, &raw); err != nil {
			return nil, err
		}
		hold, err := decodeExecutionHold(target, active, raw)
		if err != nil {
			return nil, err
		}
		holds[target] = hold
	}
	return holds, rows.Err()
}

func persistExecutionHold(ctx context.Context, tx *sql.Tx, receipt ExecutionStopReceipt) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_execution_holds(project,kind,goal_id,task_id,generation,active,stop_receipt)
 VALUES(?,?,?,?,?,1,?) ON CONFLICT(project,kind,goal_id,task_id) DO UPDATE SET
 generation=excluded.generation,active=1,stop_receipt=excluded.stop_receipt`, receipt.Target.Project, receipt.Target.Kind, receipt.Target.Goal, receipt.Target.Task, receipt.Generation, canonicalJSON(receipt))
	return err
}

func clearProjectExecutionHolds(ctx context.Context, tx *sql.Tx, project ProjectKey) error {
	_, err := tx.ExecContext(ctx, "UPDATE flow_execution_holds SET active=0 WHERE project=? AND active=1", project)
	return err
}

func clearExecutionHold(ctx context.Context, tx *sql.Tx, target ExecutionTarget, generation uint64) error {
	result, err := tx.ExecContext(ctx, `UPDATE flow_execution_holds SET active=0
 WHERE project=? AND kind=? AND goal_id=? AND task_id=? AND generation=? AND active=1`, target.Project, target.Kind, target.Goal, target.Task, generation)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 && generation != 0 {
		var inactive bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_holds
 WHERE project=? AND kind=? AND goal_id=? AND task_id=? AND generation=? AND active=0)`, target.Project, target.Kind, target.Goal, target.Task, generation).Scan(&inactive); err != nil {
			return err
		}
		if !inactive {
			return ErrExecutionStartStale
		}
	}
	return nil
}

func executionTargetAncestors(target ExecutionTarget) []ExecutionTarget {
	project := ExecutionTarget{Kind: TargetProject, Project: target.Project}
	if target.Kind == TargetProject {
		return []ExecutionTarget{project}
	}
	goal := ExecutionTarget{Kind: TargetGoal, Project: target.Project, Goal: target.Goal}
	if target.Kind == TargetGoal {
		return []ExecutionTarget{project, goal}
	}
	return []ExecutionTarget{project, goal, target}
}

func loadEffectiveExecutionHolds(ctx context.Context, tx *sql.Tx, target ExecutionTarget) ([]ExecutionTarget, error) {
	target, err := target.canonical()
	if err != nil {
		return nil, err
	}
	var blockers []ExecutionTarget
	for _, candidate := range executionTargetAncestors(target) {
		hold, err := loadExecutionHold(ctx, tx, candidate)
		if err != nil {
			return nil, err
		}
		if hold.Active {
			blockers = append(blockers, candidate)
		}
	}
	return blockers, nil
}

func effectiveExecutionHold(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, task TaskID) (bool, error) {
	blockers, err := loadEffectiveExecutionHolds(ctx, tx, ExecutionTarget{Project: project, Goal: goal, Task: task})
	return len(blockers) != 0, err
}

func filterExecutionHeldCandidates(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID, ready []WorkDecision) ([]WorkDecision, int, error) {
	holds, err := loadActiveExecutionHolds(ctx, tx, project)
	if err != nil {
		return nil, 0, err
	}
	available := make([]WorkDecision, 0, len(ready))
	heldCount := 0
	for _, candidate := range ready {
		target := ExecutionTarget{Kind: TargetTask, Project: project, Goal: goal, Task: candidate.Task}
		if len(effectiveExecutionHolds(target, holds)) != 0 {
			heldCount++
			continue
		}
		available = append(available, candidate)
	}
	return available, heldCount, nil
}

func effectiveExecutionHoldForRun(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (bool, error) {
	var goal GoalID
	var task TaskID
	var workflow, contextKey string
	err := tx.QueryRowContext(ctx, `SELECT g.goal_id,g.task_id,r.workflow_id,COALESCE(json_extract(u.definition,'$.ContextKey'),'') FROM flow_execution_records r
 JOIN flow_workflows g ON g.project=r.project AND g.id=r.workflow_id
 JOIN flow_work_units u ON u.project=r.project AND u.workflow_id=r.workflow_id AND u.id=r.work_unit
 WHERE r.project=? AND r.id=?`, project, run).Scan(&goal, &task, &workflow, &contextKey)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrStaleRun
	}
	if err != nil {
		return false, err
	}
	if held, err := preservedSourceWorkHeld(ctx, tx, project, workflow, contextKey); err != nil || held {
		return held, err
	}
	return effectiveExecutionHold(ctx, tx, project, goal, task)
}

func targetIncludes(target ExecutionTarget, ref ScopeTaskRef) bool {
	switch target.Kind {
	case TargetProject:
		return true
	case TargetGoal:
		return target.Goal == ref.Goal
	case TargetTask:
		return target.Goal == ref.Goal && target.Task == ref.Task
	default:
		return false
	}
}

func loadExecutionTargetRuns(ctx context.Context, tx *sql.Tx, target ExecutionTarget) ([]string, error) {
	runs, err := loadScopeExistingRuns(ctx, tx, target.Project)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, run := range runs {
		if targetIncludes(target, run.Ref) {
			out = append(out, run.Run)
		}
	}
	slices.Sort(out)
	return out, nil
}

func loadExecutionTargetDispatches(ctx context.Context, tx *sql.Tx, target ExecutionTarget) ([]ExecutionDispatch, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.goal_id,g.task_id,r.id,r.epoch,r.claim_token
 FROM flow_execution_records r JOIN flow_workflows g ON g.project=r.project AND g.id=r.workflow_id
 JOIN flow_claims s ON s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token AND s.state='active'
 WHERE r.project=? AND r.state='running' ORDER BY g.goal_id,g.task_id,r.id`, target.Project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutionDispatch
	for rows.Next() {
		dispatch := ExecutionDispatch{Project: target.Project}
		if err := rows.Scan(&dispatch.Goal, &dispatch.Task, &dispatch.RunID, &dispatch.Epoch, &dispatch.ClaimToken); err != nil {
			return nil, err
		}
		if targetIncludes(target, ScopeTaskRef{Goal: dispatch.Goal, Task: dispatch.Task}) {
			out = append(out, dispatch)
		}
	}
	return out, rows.Err()
}

func persistStoppedDispatches(ctx context.Context, tx *sql.Tx, dispatches []ExecutionDispatch) error {
	for _, dispatch := range dispatches {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO flow_execution_stopped_dispatches
 (project,run_id,epoch,claim_token) VALUES(?,?,?,?)`, dispatch.Project, dispatch.RunID, dispatch.Epoch, dispatch.ClaimToken); err != nil {
			return err
		}
	}
	return nil
}

func persistExecutionStop(ctx context.Context, tx *sql.Tx, command StopExecutionCommand, digest [32]byte, receipt ExecutionStopReceipt, dispatches []ExecutionDispatch) error {
	if err := persistStoppedDispatches(ctx, tx, dispatches); err != nil {
		return err
	}
	if err := persistCommand(ctx, tx, command.Target.Project, command.CommandID, string(command.Target.Project), "", digest, receipt); err != nil {
		return err
	}
	return persistExecutionHold(ctx, tx, receipt)
}

func executionTargetExists(ctx context.Context, tx *sql.Tx, target ExecutionTarget) (bool, error) {
	if target.Kind == TargetProject {
		return true, nil
	}
	query := `SELECT EXISTS(SELECT 1 FROM flow_goals WHERE project=? AND id=?)`
	args := []any{target.Project, target.Goal}
	if target.Kind == TargetTask {
		query = `SELECT EXISTS(SELECT 1 FROM flow_tasks WHERE project=? AND goal_id=? AND id=?)`
		args = append(args, target.Task)
	}
	var exists bool
	err := tx.QueryRowContext(ctx, query, args...).Scan(&exists)
	return exists, err
}
