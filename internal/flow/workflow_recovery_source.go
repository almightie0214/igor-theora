package flow

import (
	"context"
	"database/sql"
	"errors"
)

// Recovery follows the current attempt (or its explicit investigation source).
// An unbound historical Task can inspect its current implementation node's
// indexed latest attempt at explicit Start, never collect all old candidates.
func currentCompletionSource(ctx context.Context, tx *sql.Tx, b GoalBundle, task TaskID) (TaskCompletionRun, error) {
	g := lineageTask(b, task).Workflow
	var run string
	var node WorkID
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.work_unit FROM flow_current_execution c JOIN flow_execution_records r ON r.project=c.project AND r.id=c.run_id WHERE c.project=? AND c.task_id=?`, b.Project, task).Scan(&run, &node)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TaskCompletionRun{}, err
	}
	for _, definition := range g.Units {
		if definition.ID == node && definition.Investigation != nil {
			run, node = definition.Investigation.Source.Run, definition.Investigation.Source.WorkUnit
			break
		}
	}
	if run == "" {
		return historicalCompletionSource(ctx, tx, b.Project, g)
	}
	binding, ok := developmentBinding(g, node)
	if ok && binding.Retired {
		return TaskCompletionRun{}, ErrTaskCompletionStageUnsupported
	}
	out, err := readCompletionSource(ctx, tx, b.Project, run, binding.Stage)
	if errors.Is(err, ErrInvalidResult) {
		return historicalCompletionSource(ctx, tx, b.Project, g)
	}
	return out, err
}

func historicalCompletionSource(ctx context.Context, tx *sql.Tx, project ProjectKey, g WorkflowSpecification) (TaskCompletionRun, error) {
	for _, node := range g.Units {
		binding, _ := developmentBinding(g, node.ID)
		if binding.Retired || node.Investigation != nil {
			continue
		}
		var run string
		err := tx.QueryRowContext(ctx, `SELECT n.current_execution FROM flow_work_progress n WHERE n.project=? AND n.workflow_id=? AND n.id=? AND n.state IN ('parked','failed') AND n.current_execution IS NOT NULL`, project, g.WorkflowRun, node.ID).Scan(&run)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return TaskCompletionRun{}, err
		}
		candidate, err := readCompletionSource(ctx, tx, project, run, binding.Stage)
		if err != nil {
			return TaskCompletionRun{}, err
		}
		if candidate.Class == "success" || candidate.ResultDigest == [32]byte{} {
			continue
		}
		return candidate, nil
	}
	return TaskCompletionRun{}, ErrNotFound
}

func readCompletionSource(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, stage DevelopmentStage) (TaskCompletionRun, error) {
	out := TaskCompletionRun{Run: run, Stage: stage}
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT r.work_unit,r.workflow_id,r.state,r.result_digest,COALESCE(json_extract(c.summary,'$.Class'),json_extract(r.result,'$.Class'),''),COALESCE(json_extract(c.summary,'$.Reason'),json_extract(r.result,'$.Reason'),''),COALESCE(json_extract(c.summary,'$.EffectState'),json_extract(r.result,'$.EffectState'),'') FROM flow_execution_records r LEFT JOIN flow_current_execution c ON c.project=r.project AND c.run_id=r.id WHERE r.project=? AND r.id=?`, project, run).Scan(&out.WorkUnit, &out.WorkflowRun, &out.State, &digest, &out.Class, &out.Reason, &out.EffectState)
	if err != nil {
		return out, err
	}
	if len(digest) != 32 {
		return out, ErrInvalidResult
	}
	copy(out.ResultDigest[:], digest)
	return out, nil
}

func recoverySourceRuns(ctx context.Context, tx *sql.Tx, project ProjectKey, graph string, node string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY id`, project, graph, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
