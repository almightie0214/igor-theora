package flow

import (
	"context"
	"database/sql"
	"errors"
)

// A completed TaskCompletion owner continuation confirms only its exact old
// submission result. Operation no-start evidence alone grants no recovery.
func submissionRecoveryConfirmed(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, digest []byte) (bool, error) {
	var accepted int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM flow_events e JOIN flow_execution_records r ON r.project=e.project AND r.id=e.run_id
 WHERE e.project=? AND e.run_id=? AND r.result_digest=? AND json_extract(e.evidence,'$.Kind')='task_completion_continue'
 AND json_extract(e.evidence,'$.Continued')=1 AND json_extract(e.evidence,'$.SubmissionNotStarted')=1 LIMIT 1`, project, run, digest).Scan(&accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	q, err := readSubmissionRecoveryOrigin(ctx, tx, ExecutionRequest{Project: project}, run)
	if err != nil {
		return false, err
	}
	evidence, err := readSubmissionRecoveryReceipt(ctx, tx, q, run)
	if err != nil || evidence == nil {
		return false, err
	}
	if err = ownerGateEffectsSettled(ctx, tx, q); err != nil {
		if errors.Is(err, ErrIntegrationReconciliationRequired) {
			return false, nil
		}
		return false, err
	}
	var retained int
	err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, project, run, project, run).Scan(&retained)
	return err == nil && retained == 0, err
}
