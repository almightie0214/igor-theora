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
	err := tx.QueryRowContext(ctx, `SELECT w.id,w.project,w.goal_id,w.task_id,w.previous_checkpoint,w.last_checkpoint,w.reason FROM flow_current_workflows c JOIN flow_workflows w ON w.project=c.project AND w.id=c.workflow_id WHERE c.project=? AND c.task_id=?`, project, task).Scan(&w.ID, &w.Project, &w.Goal, &w.Task, &w.PreviousCheckpoint, &w.LastCheckpoint, &w.Reason)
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
	err := tx.QueryRowContext(ctx, `SELECT execution_id,workspace_source,accounting_source FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND context_key=?`, q.Project, q.WorkflowRun, q.ContextKey).Scan(&q.ContextSourceRun, &q.WorkspaceSourceRun, &q.AccountingSourceRun)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// Settlement cannot choose context. Only a selected current execution may update
// its own workspace/accounting projection; late source evidence remains original.
func persistWorkflowSessionSource(ctx context.Context, tx *sql.Tx, c SettleCommand) error {
	_, err := tx.ExecContext(ctx, `UPDATE flow_workflow_session_sources SET workspace_source=?,accounting_source=? WHERE project=? AND execution_id=? AND EXISTS(SELECT 1 FROM flow_work_progress p WHERE p.project=? AND p.current_execution=?)`, c.RunID, c.RunID, c.Project, c.RunID, c.Project, c.RunID)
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
		if u.SessionPurpose == "" && u.Work.Kind == "executor" {
			u.SessionPurpose = "work:" + string(u.ID)
		}
		if u.ContextKey == "" {
			u.ContextKey = u.SessionPurpose
		}
	}
	return g
}

func persistRegisteredWork(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID, g WorkflowSpecification) error {
	for _, u := range g.Units {
		var dependencies []WorkDependency
		for _, d := range g.Requirements {
			if d.To == u.ID {
				dependencies = append(dependencies, d)
			}
		}
		existing, err := readWorkUnit(ctx, tx, project, g.WorkflowRun, u.ID)
		if err == nil {
			var declared []byte
			if err = tx.QueryRowContext(ctx, `SELECT requirements FROM flow_work_units WHERE project=? AND workflow_id=? AND id=?`, project, g.WorkflowRun, u.ID).Scan(&declared); err != nil {
				return err
			}
			if !reflect.DeepEqual(existing, u) || !bytes.Equal(declared, canonicalJSON(sortValues(dependencies))) {
				return ErrIdempotencyConflict
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES(?,?,?,?,?,?,?,?)`, project, g.WorkflowRun, u.ID, u.Parent, u.Meaning, u.SessionPurpose, canonicalJSON(u), canonicalJSON(sortValues(dependencies))); err != nil {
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
