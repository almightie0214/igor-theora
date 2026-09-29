package flow

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

//go:embed workflow_schema.sql
var workflowSchema string

// Preclaim planning reads the same Session pointer as admission, without
// creating workflow/unit rows or granting execution authority.
func planWorkflowSession(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	w, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	q.WorkflowRun = w.ID
	g, err := loadHandoffGraph(ctx, tx, *q)
	if err != nil {
		return err
	}
	u := workflowNodeUnit(g, q.Node)
	if err = selectWorkflowUnit(ctx, tx, *q, &u); err != nil {
		return err
	}
	if strings.HasPrefix(u.SessionPurpose, "review:") {
		u.SessionPurpose = "review:" + u.ID
	}
	q.WorkUnit, q.SessionPurpose = u.ID, u.SessionPurpose
	return loadWorkflowSessionSource(ctx, tx, q)
}

func ensureWorkflowClaim(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	if q.ResumeExisting {
		return loadWorkflowAttempt(ctx, tx, q)
	}
	w, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if errors.Is(err, sql.ErrNoRows) {
		var history bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_runs WHERE project=? AND graph_id=?)`, q.Project, q.ExecutionGraph.ID).Scan(&history); err != nil {
			return err
		}
		if history {
			return ErrWorkflowHistory
		}
		w, err = createWorkflow(ctx, tx, *q, "first_claim", string(q.ExecutionGraph.ID))
	}
	if err != nil {
		return err
	}
	q.WorkflowRun, q.WorkUnit = w.ID, "node:"+string(q.Node)
	g, err := loadHandoffGraph(ctx, tx, *q)
	if err != nil {
		return err
	}
	u := workflowNodeUnit(g, q.Node)
	u.WorkflowRun = w.ID
	if err = selectWorkflowUnit(ctx, tx, *q, &u); err != nil {
		return err
	}
	if strings.HasPrefix(u.SessionPurpose, "review:") {
		u.SessionPurpose = "review:" + u.ID
	}
	q.WorkUnit = u.ID
	q.SessionPurpose = u.SessionPurpose
	if err = loadWorkflowSessionSource(ctx, tx, q); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_units(project,workflow_id,id,parent_id,node_id,meaning,session_purpose) VALUES(?,?,?,?,?,?,?) ON CONFLICT(project,workflow_id,id) DO NOTHING`, q.Project, w.ID, u.ID, u.Parent, u.Node, u.Meaning, u.SessionPurpose)
	if err != nil {
		return err
	}
	return registerWorkflowFindings(ctx, tx, *q)
}

// Retry/interruption keeps a unit until its completion. Re-entering an already
// completed node for a new candidate is new work, without rewriting old proof.
func selectWorkflowUnit(ctx context.Context, tx *sql.Tx, q ExecutionRequest, unit *WorkUnit) error {
	var previous string
	var completed bool
	err := tx.QueryRowContext(ctx, `SELECT a.work_unit,EXISTS(SELECT 1 FROM flow_completion_checkpoints c WHERE c.project=a.project AND c.workflow_id=a.workflow_id AND c.work_unit=a.work_unit)
 FROM flow_runs r JOIN flow_workflow_attempts a ON a.project=r.project AND a.attempt_id=r.id
 WHERE r.project=? AND r.graph_id=? AND r.node_id=? AND a.workflow_id=? ORDER BY r.graph_revision DESC,r.ordinal DESC LIMIT 1`, q.Project, q.ExecutionGraph.ID, q.Node, q.WorkflowRun).Scan(&previous, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	unit.ID = previous
	if completed {
		unit.ID = "node:" + string(q.Node) + ":" + q.RunID
	}
	return nil
}

func workflowNodeUnit(g ExecutionGraph, node NodeID) WorkUnit {
	u := WorkUnit{ID: "node:" + string(node), Node: node, Meaning: string(node), SessionPurpose: "work:" + string(node)}
	if binding, ok := developmentBinding(g, node); ok {
		u.Meaning = string(binding.Stage)
		switch binding.Stage {
		case DevelopmentImplement, DevelopmentFix:
			u.SessionPurpose = "implementation"
			if binding.BranchID != "" {
				u.SessionPurpose += ":" + binding.BranchID
			}
		case DevelopmentReview:
			u.SessionPurpose = "review:" + string(node)
		default:
			u.SessionPurpose = ""
		}
	}
	return u
}

func createWorkflow(ctx context.Context, tx *sql.Tx, q ExecutionRequest, reason, seed string) (WorkflowRun, error) {
	digest := commandDigest("workflow", []string{string(q.Project), string(q.Task), seed})
	w := WorkflowRun{ID: hex.EncodeToString(digest[:]), Project: q.Project, Goal: q.Goal, Task: q.Task, Graph: q.ExecutionGraph.ID, StartedRevision: q.ExecutionGraph.Revision, Reason: reason}
	previous, err := readCurrentWorkflow(ctx, tx, q.Project, q.Task)
	if err == nil {
		w.PreviousCheckpoint = previous.LastCheckpoint
	} else if !errors.Is(err, sql.ErrNoRows) {
		return w, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_workflows(project,id,goal_id,task_id,graph_id,started_revision,previous_checkpoint,reason) VALUES(?,?,?,?,?,?,?,?)`, w.Project, w.ID, w.Goal, w.Task, w.Graph, w.StartedRevision, w.PreviousCheckpoint, w.Reason); err != nil {
		return w, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO flow_current_workflows VALUES(?,?,?) ON CONFLICT(project,task_id) DO UPDATE SET workflow_id=excluded.workflow_id`, w.Project, w.Task, w.ID)
	return w, err
}

func readCurrentWorkflow(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID) (WorkflowRun, error) {
	var w WorkflowRun
	err := tx.QueryRowContext(ctx, `SELECT w.id,w.project,w.goal_id,w.task_id,w.graph_id,w.started_revision,w.previous_checkpoint,w.last_checkpoint,w.reason FROM flow_current_workflows c JOIN flow_workflows w ON w.project=c.project AND w.id=c.workflow_id WHERE c.project=? AND c.task_id=?`, project, task).Scan(&w.ID, &w.Project, &w.Goal, &w.Task, &w.Graph, &w.StartedRevision, &w.PreviousCheckpoint, &w.LastCheckpoint, &w.Reason)
	return w, err
}

func loadWorkflowAttempt(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	err := tx.QueryRowContext(ctx, `SELECT a.workflow_id,a.work_unit,u.session_purpose FROM flow_workflow_attempts a JOIN flow_work_units u ON u.project=a.project AND u.workflow_id=a.workflow_id AND u.id=a.work_unit WHERE a.project=? AND a.attempt_id=?`, q.Project, q.RunID).Scan(&q.WorkflowRun, &q.WorkUnit, &q.SessionPurpose)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWorkflowHistory
	}
	return err
}

func persistWorkflowAttempt(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_workflow_attempts VALUES(?,?,?,?)`, q.Project, q.RunID, q.WorkflowRun, q.WorkUnit)
	return err
}

func loadWorkflowSessionSource(ctx context.Context, tx *sql.Tx, q *ExecutionRequest) error {
	err := tx.QueryRowContext(ctx, `SELECT attempt_id FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND purpose=?`, q.Project, q.WorkflowRun, q.SessionPurpose).Scan(&q.SessionSourceRun)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func persistWorkflowSessionSource(ctx context.Context, tx *sql.Tx, c SettleCommand) error {
	if c.AgentRun == "" {
		return nil
	}
	q := ExecutionRequest{Project: c.Project, RunID: c.RunID}
	if err := loadWorkflowAttempt(ctx, tx, &q); err != nil {
		if errors.Is(err, ErrWorkflowHistory) {
			return nil
		}
		return err
	}
	if q.SessionPurpose == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO flow_workflow_session_sources VALUES(?,?,?,?) ON CONFLICT(project,workflow_id,purpose) DO UPDATE SET attempt_id=excluded.attempt_id`, c.Project, q.WorkflowRun, q.SessionPurpose, q.RunID)
	return err
}

func readWorkUnit(ctx context.Context, tx *sql.Tx, project ProjectKey, workflow, id string) (WorkUnit, error) {
	var u WorkUnit
	err := tx.QueryRowContext(ctx, `SELECT id,workflow_id,parent_id,node_id,meaning,session_purpose FROM flow_work_units WHERE project=? AND workflow_id=? AND id=?`, project, workflow, id).Scan(&u.ID, &u.WorkflowRun, &u.Parent, &u.Node, &u.Meaning, &u.SessionPurpose)
	return u, err
}

// QueryCurrentWorkflow reads only current identity and the last immutable
// completion reference; transcripts and attempt result bodies remain separate.
func (r Root) QueryCurrentWorkflow(ctx context.Context, project ProjectKey, task TaskID) (out WorkflowRun, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		out, err = readCurrentWorkflow(ctx, tx, project, task)
		return err
	})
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
