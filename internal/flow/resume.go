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
		if r.store.runtime.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		q, err := resumeTarget(ctx, tx, c)
		if err != nil {
			return err
		}
		if err = resumeProjection(ctx, tx, q, r.store.runtime.policy.Capacity); err != nil {
			return err
		}
		receipt = ResumeReceipt{true, c.ExpectedRun, c.BudgetReference}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.ExpectedRun, c.ExpectedRun, digest, receipt)
	})
	if err != nil {
		return ResumeReceipt{}, err
	}
	return receipt, nil
}

func resumeProjection(ctx context.Context, tx *sql.Tx, q ExecutionRequest, capacity int) error {
	_, err := tx.ExecContext(ctx, "UPDATE flow_nodes SET state='pending',retry_delay_ns=0,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", canonicalJSON([]DecisionReason{{Code: "resumed"}}), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node)
	if err != nil {
		return err
	}
	return settleProjections(ctx, tx, q, capacity)
}

func resumeTarget(ctx context.Context, tx *sql.Tx, c ResumeParkedCommand) (ExecutionRequest, error) {
	q := ExecutionRequest{Project: c.Project, RunID: c.ExpectedRun}
	var data []byte
	var state, runState string
	var current string
	err := tx.QueryRowContext(ctx, `SELECT r.result,r.state,n.state,r.graph_id,t.graph_revision,r.node_id,t.goal_id,
 (SELECT id FROM flow_runs x WHERE x.project=r.project AND x.graph_id=r.graph_id AND x.node_id=r.node_id ORDER BY graph_revision DESC,ordinal DESC LIMIT 1)
 FROM flow_runs r JOIN flow_tasks t ON t.project=r.project AND t.graph_id=r.graph_id
 JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision AND n.id=r.node_id
 WHERE r.project=? AND r.id=?`, c.Project, c.ExpectedRun).Scan(&data, &runState, &state, &q.ExecutionGraph.ID, &q.ExecutionGraph.Revision, &q.Node, &q.Goal, &current)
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
