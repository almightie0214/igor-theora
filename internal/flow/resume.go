package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

var ErrResumeDenied = errors.New("resume_denied")

// BudgetReference is newly approved evidence from a trusted in-process caller,
// not a model-generated permission. Resume never resets consumed retries.
type ResumeParkedCommand struct {
	Project         ProjectKey
	CommandID       string
	ExpectedRun     string
	BudgetReference string
}
type ResumeReceipt struct {
	StoppedProcess  *StoppedProcessContinuationEvidence `json:",omitempty"`
	Resumed         bool
	RunID           string
	BudgetReference string
}

func (r Root) ResumeParked(ctx context.Context, c ResumeParkedCommand) (ResumeReceipt, error) {
	var receipt ResumeReceipt
	if r.store == nil {
		return receipt, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return receipt, err
	}
	if blank(c.ExpectedRun) || !utf8.ValidString(c.ExpectedRun) || !utf8.ValidString(c.BudgetReference) {
		return receipt, ErrResumeDenied
	}
	digest := commandDigest("resume", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &receipt)
		if err != nil || found {
			return err
		}
		if !r.store.runtime.initialized {
			return ErrRuntimeUnavailable
		}
		q, err := resumeTarget(ctx, tx, c)
		if err != nil {
			return err
		}
		if err = resumeProjection(ctx, tx, q); err != nil {
			return err
		}
		receipt = ResumeReceipt{Resumed: true, RunID: c.ExpectedRun, BudgetReference: c.BudgetReference}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.ExpectedRun, c.ExpectedRun, digest, receipt)
	})
	if err != nil {
		return ResumeReceipt{}, err
	}
	return receipt, nil
}

func resumeProjection(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	_, err := tx.ExecContext(ctx, "UPDATE flow_work_progress SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND workflow_id=?  AND id=?", canonicalJSON([]DecisionReason{{Code: "resumed"}}), q.Project, q.WorkflowRun, q.WorkUnit)
	if err != nil {
		return err
	}
	return settleProjections(ctx, tx, q)
}

func resumeTarget(ctx context.Context, tx *sql.Tx, c ResumeParkedCommand) (ExecutionRequest, error) {
	q := ExecutionRequest{Project: c.Project, RunID: c.ExpectedRun}
	var data []byte
	var state, runState string
	var current string
	err := tx.QueryRowContext(ctx, `SELECT r.result,r.state,n.state,r.workflow_id,r.work_unit,t.goal_id,
 (SELECT id FROM flow_execution_records x WHERE x.project=r.project AND x.workflow_id=r.workflow_id AND x.work_unit=r.work_unit ORDER BY execution_sequence DESC LIMIT 1)
 FROM flow_execution_records r JOIN flow_tasks t ON t.project=r.project AND t.workflow_id=r.workflow_id
 JOIN flow_work_records n ON n.project=t.project AND n.workflow_id=t.workflow_id  AND n.id=r.work_unit
 WHERE r.project=? AND r.id=?`, c.Project, c.ExpectedRun).Scan(&data, &runState, &state, &q.WorkflowRun, &q.WorkUnit, &q.Goal, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return q, ErrResumeDenied
	}
	if err != nil {
		return q, err
	}
	if state != "parked" || runState != "suspended" || current != c.ExpectedRun {
		return q, ErrResumeDenied
	}
	var result SettleCommand
	if err = json.Unmarshal(data, &result); err != nil {
		return q, err
	}
	if !resumable(result, c.BudgetReference) {
		return q, ErrResumeDenied
	}
	if result.Prerequisite != nil {
		return q, ErrResumeDenied
	}
	return q, rejectIntegrationCheckpointResume(ctx, tx, q, result)
}
func resumable(c SettleCommand, budget string) bool {
	// Explicit operator continuation is distinct from automatic crash replay.
	// The latest suspended result must prove settled effects and retain its
	// checkpoint. Integration stages still require same-round fresh-attempt reentry below.
	if c.EffectState != "settled" || len(c.Checkpoint) == 0 {
		return false
	}
	switch c.Class {
	case "parked":
		return true
	case "budget_exhausted":
		return !blank(budget) && budget != c.BudgetEvidence
	default:
		return false
	}
}
