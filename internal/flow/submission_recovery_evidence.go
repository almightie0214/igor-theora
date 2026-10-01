package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// SubmissionRecoveryEvidence is current owner evidence, separate from the
// original immutable result and from any supervisor's assessment of it.
type SubmissionRecoveryEvidence struct {
	SourceRun                                            string
	ResultDigest, ContinuationReceipt, NotStartedReceipt [32]byte
}

func readSubmissionRecoveryLineage(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (*SubmissionRecoveryEvidence, error) {
	seen := make(map[string]bool)
	for run := q.ContinuationRun; run != ""; {
		if seen[run] {
			return nil, ErrStaleRun
		}
		seen[run] = true
		prior, err := readSubmissionRecoveryOrigin(ctx, tx, q, run)
		if err != nil {
			return nil, err
		}
		if [4]string{string(prior.Goal), string(prior.Task), prior.WorkflowRun, string(prior.WorkUnit)} != [4]string{string(q.Goal), string(q.Task), q.WorkflowRun, string(q.WorkUnit)} {
			return nil, nil
		}
		evidence, err := readSubmissionRecoveryReceipt(ctx, tx, q, run)
		if evidence != nil || err != nil {
			return evidence, err
		}
		run = prior.ContinuationRun
	}
	return nil, nil
}

func readSubmissionRecoveryOrigin(ctx context.Context, tx *sql.Tx, q ExecutionRequest, run string) (ExecutionRequest, error) {
	var raw []byte
	var prior ExecutionRequest
	var workflow string
	var work WorkID
	var goal GoalID
	var task TaskID
	if err := tx.QueryRowContext(ctx, `SELECT e.origin,e.workflow_id,e.work_unit,w.goal_id,w.task_id FROM flow_executions e JOIN flow_workflows w ON w.project=e.project AND w.id=e.workflow_id WHERE e.project=? AND e.id=?`, q.Project, run).Scan(&raw, &workflow, &work, &goal, &task); err != nil {
		return prior, errors.Join(ErrStaleRun, err)
	}
	if json.Unmarshal(raw, &prior) != nil || prior.RunID != run || [5]string{string(prior.Project), string(prior.Goal), string(prior.Task), prior.WorkflowRun, string(prior.WorkUnit)} != [5]string{string(q.Project), string(goal), string(task), workflow, string(work)} {
		return prior, ErrStaleRun
	}
	return prior, nil
}

func readSubmissionRecoveryReceipt(ctx context.Context, tx *sql.Tx, q ExecutionRequest, run string) (*SubmissionRecoveryEvidence, error) {
	var raw, digest, claim []byte
	err := tx.QueryRowContext(ctx, `SELECT e.evidence,r.result_digest,o.claim FROM flow_events e
 JOIN flow_execution_records r ON r.project=e.project AND r.id=e.run_id
 JOIN flow_execution_operations o ON o.project=r.project AND o.run_id=r.id AND o.operation_id='seal-submission'
 WHERE e.project=? AND e.run_id=? AND json_extract(e.evidence,'$.Kind')='task_completion_continue'
 ORDER BY e.sequence DESC LIMIT 1`, q.Project, run).Scan(&raw, &digest, &claim)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt TaskCompletionRecoveryReceipt
	var original ExecutionRequest
	if json.Unmarshal(raw, &receipt) != nil || json.Unmarshal(claim, &original) != nil {
		return nil, ErrInvalidResult
	}
	if !receipt.SubmissionNotStarted {
		return nil, nil
	}
	if !submissionContinuationMatches(q, run, receipt, original, digest) {
		return nil, ErrStaleRun
	}
	if err = validateUnsealedSubmissionConfirmation(ctx, tx, receipt.Command); err != nil {
		return nil, err
	}
	var confirmation []byte
	if err = tx.QueryRowContext(ctx, `SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, q.Project, run).Scan(&confirmation); err != nil {
		return nil, err
	}
	out := &SubmissionRecoveryEvidence{SourceRun: run, ResultDigest: receipt.Command.ResultDigest, ContinuationReceipt: commandDigest("submission_recovery", receipt)}
	copy(out.NotStartedReceipt[:], confirmation)
	return out, nil
}
