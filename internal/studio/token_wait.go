package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	tokenUsageReconciliationWait      = "token_usage_reconciliation_required"
	tokenUsageOwnerDecisionWait       = "token_usage_owner_decision_required"
	tokenAllocationReconciliationWait = "token_allocation_reconciliation_required"
	tokenAssessmentPersistenceWait    = "token_assessment_persistence_uncommitted"
)

type tokenWaitError struct {
	reason string
	cause  error
}

type tokenPersistenceError struct{ cause error }

func (e *tokenPersistenceError) Error() string { return e.cause.Error() }
func (e *tokenPersistenceError) Unwrap() error { return e.cause }

func tokenPersistenceBoundary(cause error) error {
	var boundary *transactionBoundaryError
	if errors.As(cause, &boundary) {
		return &tokenPersistenceError{cause: cause}
	}
	return cause
}

func (e *tokenWaitError) Error() string { return e.cause.Error() }
func (e *tokenWaitError) Is(target error) bool {
	return target != ErrRunWaiting && errors.Is(e.cause, target)
}

func tokenWait(reason string, cause error) error {
	if cause == nil {
		cause = ErrRunWaiting
	}
	return &tokenWaitError{reason: reason, cause: cause}
}

func tokenWaitReasons(err error) []string {
	var wait *tokenWaitError
	if errors.As(err, &wait) {
		return []string{wait.reason}
	}
	return nil
}

func (s *Store) tokenUsageWaitReason(ctx context.Context, run AgentRunID) (string, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i ON i.dispatch=r.dispatch
 WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND r.kind='recovery_decision'
 AND NOT EXISTS(SELECT 1 FROM studio_http_responses resolved WHERE resolved.dispatch=r.dispatch
  AND (resolved.kind='retry_disposition'
   OR (resolved.kind='confirmation' AND json_extract(resolved.evidence,'$.Effect') IN ('ended','not_dispatched'))
   OR (resolved.kind='response' AND json_extract(resolved.evidence,'$.OAuth.Result.terminal.effect')='ended')))
 ORDER BY r.rowid DESC LIMIT 1`, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return tokenUsageReconciliationWait, nil
	}
	if err != nil {
		return "", err
	}
	var decision checkpointRetryDisposition
	if json.Unmarshal(raw, &decision) != nil || decision.Run != run || decision.Action == "" || decision.NextAction == "" {
		return "", ErrConflict
	}
	return tokenUsageOwnerDecisionWait, nil
}
