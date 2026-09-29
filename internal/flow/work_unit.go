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
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		q, err := r.store.activeWorkflowAttempt(ctx, tx, c.Project, c.RunID, c.Epoch, c.ClaimToken)
		if err != nil {
			return err
		}
		if err = validateSubunit(c.Unit, q); err != nil {
			return err
		}
		parent, err := readWorkUnit(ctx, tx, c.Project, q.WorkflowRun, c.Unit.Parent)
		if err != nil || parent.Node != q.Node {
			return ErrWorkUnit
		}
		var completed bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_completion_checkpoints WHERE project=? AND workflow_id=? AND work_unit=?)`, c.Project, q.WorkflowRun, parent.ID).Scan(&completed); err != nil {
			return err
		}
		if completed {
			return ErrWorkUnit
		}
		out = c.Unit
		out.Node, out.SessionPurpose = q.Node, q.SessionPurpose
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_work_units VALUES(?,?,?,?,?,?,?)`, c.Project, out.WorkflowRun, out.ID, out.Parent, out.Node, out.Meaning, out.SessionPurpose)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, out.ID, c.RunID, digest, out)
	})
	return out, err
}

func validateSubunit(u WorkUnit, q ExecutionRequest) error {
	for _, text := range []string{u.ID, u.WorkflowRun, u.Parent, u.Meaning} {
		if blank(text) || len(text) > 1024 || !utf8.ValidString(text) {
			return ErrWorkUnit
		}
	}
	if strings.HasPrefix(u.ID, "node:") || strings.HasPrefix(u.ID, "findings:") || u.WorkflowRun != q.WorkflowRun || u.Node != "" || u.SessionPurpose != "" {
		return ErrWorkUnit
	}
	return nil
}

func (s *store) activeWorkflowAttempt(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, epoch int64, token string) (ExecutionRequest, error) {
	q := ExecutionRequest{Project: project, RunID: run}
	if err := s.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: project, RunID: run, Epoch: epoch, ClaimToken: token}); err != nil {
		return q, err
	}
	err := tx.QueryRowContext(ctx, `SELECT r.node_id,t.id,t.goal_id FROM flow_runs r JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id JOIN flow_claims c ON c.project=r.project AND c.run_id=r.id WHERE r.project=? AND r.id=? AND r.state='running' AND r.epoch=? AND r.claim_token=? AND c.state='active'`, project, run, epoch, token).Scan(&q.Node, &q.Task, &q.Goal)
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
		if err != nil || u.Parent == "" || u.Node != q.Node || strings.HasPrefix(u.ID, "findings:") {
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

func persistCompletion(ctx context.Context, tx *sql.Tx, q ExecutionRequest, command, unit, outcome string, evidence CompletionEvidence) (CompletionCheckpoint, error) {
	digest := commandDigest("completion_checkpoint", []string{string(q.Project), q.WorkflowRun, unit})
	out := CompletionCheckpoint{ID: hex.EncodeToString(digest[:]), WorkflowRun: q.WorkflowRun, WorkUnit: unit, Outcome: outcome, SourceAttempt: q.RunID, CompletionEvidence: evidence}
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
	_, err = persistCompletion(ctx, tx, q, "settle:"+c.ResultID, q.WorkUnit, c.Outcome, evidence)
	if err != nil {
		return err
	}
	return persistWorkflowFindings(ctx, tx, q, c)
}

func loadAttemptCompletion(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (*CompletionCheckpoint, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT c.evidence FROM flow_workflow_attempts a JOIN flow_completion_checkpoints c ON c.project=a.project AND c.workflow_id=a.workflow_id AND c.work_unit=a.work_unit WHERE a.project=? AND a.attempt_id=? AND c.source_attempt=a.attempt_id`, project, run).Scan(&raw)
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
