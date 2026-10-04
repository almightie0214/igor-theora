package flow

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

//go:embed workflow_schema.sql
var workflowSchema string

// Planning reads registered work and selected context without creating authority.
func planWorkflowSession(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	w, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	q.WorkflowRun = w.ID
	q.StartCommit = w.StartCommit
	u, err := readWorkUnit(ctx, tx, q.Project, w.ID, q.WorkUnit)
	if err != nil {
		return err
	}
	q.SessionPurpose, q.ContextKey = u.SessionPurpose, u.ContextKey
	return loadWorkflowSessionSource(ctx, tx, q)
}

func ensureWorkflowClaim(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	w, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err != nil {
		return err
	}
	if q.WorkflowRun != "" && q.WorkflowRun != w.ID {
		return ErrStaleRun
	}
	q.WorkflowRun = w.ID
	q.StartCommit = w.StartCommit
	u, err := readWorkUnit(ctx, tx, q.Project, w.ID, q.WorkUnit)
	if err != nil {
		return err
	}
	if u.ExecutorKey != q.ExecutorKey || u.Policy == nil || *u.Policy != q.Policy {
		return ErrStaleRun
	}
	q.SessionPurpose, q.ContextKey = u.SessionPurpose, u.ContextKey
	if q.ResumeExisting {
		return nil
	}
	if err = loadWorkflowSessionSource(ctx, tx, q); err != nil {
		return err
	}
	if err = registerWorkflowFindings(ctx, tx, *q); err != nil {
		return fmt.Errorf("work findings: %w", err)
	}
	return nil
}

func createWorkflow(ctx context.Context, tx *sql.Tx, q ExecutionRequest, reason, seed string) (WorkflowRun, error) {
	digest := commandDigest("workflow", []string{string(q.Project), string(q.Task), seed})
	w := WorkflowRun{ID: hex.EncodeToString(digest[:]), Project: q.Project, Goal: q.Goal, Task: q.Task, Reason: reason}
	previous, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err == nil {
		w.PreviousCheckpoint = previous.LastCheckpoint
	} else if !errors.Is(err, sql.ErrNoRows) {
		return w, err
	}
	var specification WorkflowSpecification
	if q.WorkflowRun != "" {
		specification, err = readWorkflowSpecification(ctx, tx, q.Project, q.WorkflowRun)
		if err != nil {
			return w, err
		}
	}
	specification.WorkflowRun = w.ID
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_workflows(project,id,goal_id,task_id,previous_checkpoint,reason,specification) VALUES(?,?,?,?,?,?,?)`, w.Project, w.ID, w.Goal, w.Task, w.PreviousCheckpoint, w.Reason, canonicalJSON(specification)); err != nil {
		return w, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_current_workflows VALUES(?,?,?) ON CONFLICT(project,task_id) DO UPDATE SET workflow_id=excluded.workflow_id`, w.Project, w.Task, w.ID)
	return w, err
}

func readCurrentWorkflow(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID) (WorkflowRun, error) {
	var w WorkflowRun
	err := tx.QueryRowContext(ctx, `SELECT w.id,w.project,w.goal_id,w.task_id,w.previous_checkpoint,w.last_checkpoint,w.reason,COALESCE(json_extract(w.specification,'$.StartCommit'),'') FROM flow_current_workflows c JOIN flow_workflows w ON w.project=c.project AND w.id=c.workflow_id WHERE c.project=? AND c.task_id=?`, project, task).Scan(&w.ID, &w.Project, &w.Goal, &w.Task, &w.PreviousCheckpoint, &w.LastCheckpoint, &w.Reason, &w.StartCommit)
	return w, err
}

func readWorkflowSpecification(ctx context.Context, tx *sql.Tx, project ProjectKey, id string) (WorkflowSpecification, error) {
	var out WorkflowSpecification
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT specification FROM flow_workflows WHERE project=? AND id=?`, project, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func readCurrentTaskSpecifications(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) (map[TaskID]WorkflowSpecification, error) {
	query := `SELECT c.task_id,w.specification FROM flow_current_workflows c JOIN flow_workflows w ON w.project=c.project AND w.id=c.workflow_id WHERE c.project=?`
	args := []any{project}
	if goal != "" {
		query += ` AND w.goal_id=?`
		args = append(args, goal)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[TaskID]WorkflowSpecification)
	for rows.Next() {
		var task TaskID
		var raw []byte
		var specification WorkflowSpecification
		if err = rows.Scan(&task, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &specification); err != nil {
			return nil, err
		}
		out[task] = specification
	}
	return out, rows.Err()
}

func loadWorkflowAttempt(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	err := tx.QueryRowContext(ctx, `SELECT e.workflow_id,e.work_unit,u.session_purpose,json_extract(u.definition,'$.ContextKey') FROM flow_executions e JOIN flow_work_units u ON u.project=e.project AND u.workflow_id=e.workflow_id AND u.id=e.work_unit WHERE e.project=? AND e.id=?`, q.Project, q.RunID).Scan(&q.WorkflowRun, &q.WorkUnit, &q.SessionPurpose, &q.ContextKey)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWorkflowHistory
	}
	return err
}

func loadWorkflowSessionSource(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	if q.ContextKey == "" {
		return nil
	}
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT context_source,workspace_source,accounting_source,session_id,selection_revision,selection_command,preparation,handoff_digest FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND context_key=? AND purpose=?`, q.Project, q.WorkflowRun, q.ContextKey, q.SessionPurpose).Scan(&q.ContextSourceRun, &q.WorkspaceSourceRun, &q.AccountingSourceRun, &q.SelectedSession, &q.SelectionRevision, &q.SelectionCommand, &q.SessionPreparation, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil && len(digest) != len(q.SessionHandoffDigest) {
		return ErrStaleRun
	}
	copy(q.SessionHandoffDigest[:], digest)
	return err
}

func readWorkUnit(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow string, id WorkID) (WorkUnit, error) {
	var u WorkUnit
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT definition FROM flow_work_units WHERE project=? AND workflow_id=? AND id=?`, project, workflow, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &u)
	}
	return u, err
}

func registeredSpecification(g WorkflowSpecification, workflow string) WorkflowSpecification {
	g.WorkflowRun = workflow
	g.Units = slices.Clone(g.Units)
	for i := range g.Units {
		u := &g.Units[i]
		if u.AuthoredWork == "" {
			u.AuthoredWork = u.ID
		}
		u.WorkflowRun = workflow
		if u.Meaning == "" {
			u.Meaning = string(u.ID)
		}
		if u.Work.Kind == "" {
			u.Work = graphWorkContract(g, *u)
		}
		if b, ok := developmentBinding(g, u.ID); ok {
			u.Meaning = string(b.Stage)
			switch b.Stage {
			case DevelopmentImplement, DevelopmentFix:
				u.SessionPurpose = "implementation"
				if b.BranchID != "" {
					u.SessionPurpose += ":" + b.BranchID
				}
			case DevelopmentReview:
				u.SessionPurpose = "review:" + string(u.ID)
			}
		}
		if u.SessionPurpose == "" && u.ExecutorKey != "" && u.Work.Kind != "deterministic" {
			u.SessionPurpose = "work:" + string(u.ID)
		}
		if u.ContextKey == "" {
			u.ContextKey = u.SessionPurpose
		}
	}
	return g
}

func persistRegisteredWork(ctx context.Context, tx *sql.Tx, project ProjectKey, g WorkflowSpecification) error {
	for _, u := range g.Units {
		dependencies := runIncoming(g, u.ID)
		existing, err := readWorkUnit(ctx, tx, project, g.WorkflowRun, u.ID)
		if err == nil {
			var declared []byte
			if err = tx.QueryRowContext(ctx, `SELECT requirements FROM flow_work_units WHERE project=? AND workflow_id=? AND id=?`, project, g.WorkflowRun, u.ID).Scan(&declared); err != nil {
				return err
			}
			if !reflect.DeepEqual(existing, u) || !bytes.Equal(declared, canonicalJSON(dependencies)) {
				return ErrIdempotencyConflict
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES(?,?,?,?,?,?,?,?)`, project, g.WorkflowRun, u.ID, u.Parent, u.Meaning, u.SessionPurpose, canonicalJSON(u), canonicalJSON(dependencies)); err != nil {
			return err
		}
		state := WorkPending
		if b, ok := developmentBinding(g, u.ID); ok && b.Stage == DevelopmentPublish {
			state = WorkParked
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO flow_work_progress(project,workflow_id,id,state,reason) VALUES(?,?,?,?,?)`, project, g.WorkflowRun, u.ID, state, []byte("[]")); err != nil {
			return err
		}
	}
	return nil
}

func (r Root) QueryCurrentWorkflow(ctx context.Context, project ProjectKey, task TaskID) (out WorkflowRun, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error { out, err = readCurrentWorkflow(ctx, tx, project, task); return err })
	return out, err
}
func (r Root) QueryCompletionCheckpoint(ctx context.Context, project ProjectKey, id string) (out CompletionCheckpoint, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	var raw []byte
	if err = conn.QueryRowContext(ctx, `SELECT evidence FROM flow_completion_checkpoints WHERE project=? AND id=?`, project, id).Scan(&raw); err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}
