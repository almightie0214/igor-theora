package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

func (r Root) RegisterWorkUnit(ctx context.Context, c RegisterWorkUnitCommand) (out WorkUnit, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	digest := commandDigest("register_work_unit", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, e := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if e != nil || found {
			return e
		}
		q, e := r.store.activeWorkflowAttempt(ctx, tx, c.Project, c.RunID, c.Epoch, c.ClaimToken)
		if e != nil {
			return e
		}
		if e = authorizeWorkRegistration(ctx, tx, c.Unit, q); e != nil {
			return e
		}
		out, e = installRegisteredWork(ctx, tx, c, q)
		if e != nil {
			return e
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, string(out.ID), c.RunID, digest, out)
	})
	return out, err
}

func authorizeWorkRegistration(ctx context.Context, tx *sql.Tx, u WorkUnit, q ExecutionRequest) error {
	if err := validateSubunit(u, q); err != nil {
		return err
	}
	if u.SourceWork != "" {
		if _, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, u.SourceWork); err != nil {
			return ErrWorkUnit
		}
	}
	parent, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, u.Parent)
	if err != nil || parent.ID != q.WorkUnit {
		return ErrWorkUnit
	}
	var completed bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_completion_checkpoints WHERE project=? AND workflow_id=? AND work_unit=?)`, q.Project, q.WorkflowRun, parent.ID).Scan(&completed); err != nil {
		return err
	}
	if completed {
		return ErrWorkUnit
	}
	return nil
}

func installRegisteredWork(ctx context.Context, tx *sql.Tx, c RegisterWorkUnitCommand, q ExecutionRequest) (WorkUnit, error) {
	u := c.Unit
	if u.SessionPurpose == "" {
		u.SessionPurpose = q.SessionPurpose
	}
	if u.ContextKey == "" {
		u.ContextKey = q.ContextKey
	}
	if u.ExecutorKey == "" {
		if len(c.Requirements) != 0 || c.Required {
			return u, ErrWorkUnit
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES(?,?,?,?,?,?,?,?)`, c.Project, q.WorkflowRun, u.ID, u.Parent, u.Meaning, u.SessionPurpose, canonicalJSON(u), []byte("[]"))
		return u, err
	}
	g, err := readWorkflowSpecification(ctx, tx, c.Project, q.WorkflowRun)
	if err != nil {
		return u, err
	}
	g.Units = append(g.Units, u)
	g.Requirements = append(g.Requirements, c.Requirements...)
	if c.Required {
		g.Required = append(g.Required, u.ID)
	}
	if err = validateExecution(g, "work", make(map[WorkID]bool)); err != nil {
		return u, err
	}
	g = registeredSpecification(g, q.WorkflowRun)
	if err = persistRegisteredWork(ctx, tx, c.Project, q.Task, g); err != nil {
		return u, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_workflows SET specification=? WHERE project=? AND id=?`, canonicalJSON(g), c.Project, q.WorkflowRun)
	return lineageNode(g, u.ID), err
}

func validateSubunit(u WorkUnit, q ExecutionRequest) error {
	for _, value := range []string{string(u.ID), u.WorkflowRun, string(u.Parent), u.Meaning} {
		if blank(value) || len(value) > 1024 || !utf8.ValidString(value) {
			return ErrWorkUnit
		}
	}
	if u.WorkflowRun != q.WorkflowRun || u.ID == q.WorkUnit || u.Parent != q.WorkUnit {
		return ErrWorkUnit
	}
	return nil
}

func (s *store) activeWorkflowAttempt(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, epoch int64, token string) (ExecutionRequest, error) {
	q := ExecutionRequest{Project: project, RunID: run}
	if err := s.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: project, RunID: run, Epoch: epoch, ClaimToken: token}); err != nil {
		return q, err
	}
	err := tx.QueryRowContext(ctx, `SELECT r.work_unit,t.id,t.goal_id FROM flow_execution_records r JOIN flow_tasks t ON t.project=r.project AND t.workflow_id=r.workflow_id JOIN flow_claims c ON c.project=r.project AND c.run_id=r.id WHERE r.project=? AND r.id=? AND r.state='running' AND r.epoch=? AND r.claim_token=? AND c.state='active'`, project, run, epoch, token).Scan(&q.WorkUnit, &q.Task, &q.Goal)
	if err != nil {
		return q, ErrStaleRun
	}
	err = loadWorkflowAttempt(ctx, tx, &q)
	return q, err
}

// CompleteWorkUnit accepts a declared subunit, never a node or Task result.
// Replaying a command returns its immutable receipt before checking a new lease.
func (r Root) CompleteWorkUnit(ctx context.Context, c CompleteWorkUnitCommand) (out CompletionCheckpoint, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err = validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if err = validateCompletionEvidence(c.CompletionEvidence); err != nil || blank(c.Outcome) || !utf8.ValidString(c.Outcome) {
		return out, ErrWorkUnit
	}
	if c.Result != nil {
		return r.completeDispatchedWork(ctx, c)
	}
	digest := commandDigest("complete_work_unit", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		q, err := r.store.activeWorkflowAttempt(ctx, tx, c.Project, c.RunID, c.Epoch, c.ClaimToken)
		if err != nil {
			return err
		}
		u, err := readWorkUnit(ctx, tx, c.Project, q.WorkflowRun, c.WorkUnit)
		if err != nil || u.Parent == "" || u.Parent != q.WorkUnit || strings.HasPrefix(string(u.ID), "findings:") {
			return ErrWorkUnit
		}
		out, err = persistCompletion(ctx, tx, q, c.CommandID, c.WorkUnit, c.Outcome, c.CompletionEvidence)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, out.ID, c.RunID, digest, out)
	})
	return out, err
}

// Dispatched completion uses the same typed observation/acceptance transaction
// as adapter results, bound to the exact registered work before any observation.
func (r Root) completeDispatchedWork(ctx context.Context, c CompleteWorkUnitCommand) (CompletionCheckpoint, error) {
	result := *c.Result
	if result.Project != c.Project || result.RunID != c.RunID || result.Epoch != c.Epoch || result.ClaimToken != c.ClaimToken || result.Outcome != c.Outcome {
		return CompletionCheckpoint{}, ErrWorkUnit
	}
	if result.Class != "success" || result.EffectState != "settled" {
		return CompletionCheckpoint{}, ErrWorkUnit
	}
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		var unit WorkID
		if err := tx.QueryRowContext(ctx, `SELECT work_unit FROM flow_executions WHERE project=? AND id=?`, c.Project, c.RunID).Scan(&unit); err != nil {
			return err
		}
		if unit != c.WorkUnit {
			return ErrWorkUnit
		}
		return nil
	})
	if err != nil {
		return CompletionCheckpoint{}, err
	}
	result.CommandID = c.CommandID
	result.Completion = new(c.CompletionEvidence)
	receipt, err := r.settle(ctx, result, nil, r.planAcceptedDevelopment)
	if err != nil {
		return CompletionCheckpoint{}, err
	}
	if receipt.Completion == nil {
		return CompletionCheckpoint{}, ErrInvalidResult
	}
	return *receipt.Completion, nil
}

func validateCompletionEvidence(e CompletionEvidence) error {
	if e.Commit != "" && (!reviewObjectID(e.Commit) || !reviewObjectID(e.Tree)) {
		return ErrWorkUnit
	}
	if (e.Session == "") != (e.LedgerRevision == 0) || e.LedgerRevision < 0 || (e.Commit == "") != (e.Tree == "") || len(e.Evidence) == 0 || len(e.Evidence) > 64 {
		return ErrWorkUnit
	}
	for _, value := range append([]string{e.Session, e.Commit, e.Tree}, e.Evidence...) {
		if len(value) > 4096 || !utf8.ValidString(value) {
			return ErrWorkUnit
		}
	}
	for _, ref := range e.Evidence {
		if blank(ref) {
			return ErrWorkUnit
		}
	}
	return nil
}

func persistCompletion(ctx context.Context, tx *sql.Tx, q ExecutionRequest, command string, unit WorkID, outcome string, evidence CompletionEvidence) (CompletionCheckpoint, error) {
	digest := commandDigest("completion_checkpoint", []string{string(q.Project), q.WorkflowRun, string(unit)})
	out := CompletionCheckpoint{ID: hex.EncodeToString(digest[:]), WorkflowRun: q.WorkflowRun, WorkUnit: unit, Outcome: outcome, SourceExecution: q.RunID, CompletionEvidence: evidence}
	var existing []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_completion_checkpoints WHERE project=? AND id=?`, q.Project, out.ID).Scan(&existing)
	if err == nil {
		return out, fmt.Errorf("work unit %s already completed: %w", unit, ErrIdempotencyConflict)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT last_checkpoint FROM flow_workflows WHERE project=? AND id=?`, q.Project, q.WorkflowRun).Scan(&out.PreviousCheckpoint); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO flow_completion_checkpoints VALUES(?,?,?,?,?,?,?)`, q.Project, out.ID, q.WorkflowRun, unit, q.RunID, command, canonicalJSON(out)); err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_workflows SET last_checkpoint=? WHERE project=? AND id=?`, out.ID, q.Project, q.WorkflowRun)
	return out, err
}

func persistWorkUnitCompletion(ctx context.Context, tx *sql.Tx, c SettleCommand, q ExecutionRequest) error {
	if err := loadWorkflowAttempt(ctx, tx, &q); err != nil {
		// Historical attempts may still owe effect settlement. Keep that evidence
		// without converting their execution history into a new workflow.
		if errors.Is(err, ErrWorkflowHistory) {
			return nil
		}
		return err
	}
	evidence := CompletionEvidence{Evidence: []string{"result:" + c.ResultID}}
	if c.Completion != nil {
		evidence = *c.Completion
	}
	unit, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, q.WorkUnit)
	if err != nil {
		return err
	}
	if err := validateWorkflowCompletion(unit, c, evidence); err != nil {
		return err
	}
	_, err = persistCompletion(ctx, tx, q, "settle:"+c.ResultID+":"+string(q.WorkUnit), q.WorkUnit, c.Outcome, evidence)
	if err != nil {
		return err
	}
	return persistWorkflowFindings(ctx, tx, q, c)
}

func loadAttemptCompletion(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (*CompletionCheckpoint, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT c.evidence FROM flow_executions a JOIN flow_completion_checkpoints c ON c.project=a.project AND c.workflow_id=a.workflow_id AND c.work_unit=a.work_unit WHERE a.project=? AND a.id=? AND c.source_execution=a.id`, project, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out CompletionCheckpoint
	err = json.Unmarshal(raw, &out)
	return &out, err
}
