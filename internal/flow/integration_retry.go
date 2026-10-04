package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// ValidateIntegrationRetry authorizes only the retained publication operation.
// A ref observation does not replace current Start, scope, hold or resource checks.
// No transaction is held across Git I/O; Studio calls this again under its lock.
func (r Root) ValidateIntegrationRetry(ctx context.Context, intent IntegrationIntent) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		return r.store.validateIntegrationRetry(ctx, tx, intent)
	})
}

func (s *store) validateIntegrationRetry(ctx context.Context, tx *sql.Tx, intent IntegrationIntent) error {
	if err := validateRetainedIntegrationIntent(ctx, tx, intent); err != nil {
		return err
	}
	source, err := readExecutionOperationSource(ctx, tx, intent.Request.Project, intent.Request.RunID, "publish")
	if err != nil {
		return err
	}
	return s.validateIntegrationRetrySource(ctx, tx, intent, source)
}

func validateRetainedIntegrationIntent(ctx context.Context, tx *sql.Tx, intent IntegrationIntent) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT i.evidence FROM flow_integration_intents i
 WHERE i.project=? AND i.identity=? AND NOT EXISTS(SELECT 1 FROM flow_integration_settlements x WHERE x.intent=i.identity)`, intent.Request.Project, intent.Identity).Scan(&raw)
	if err != nil {
		return err
	}
	var retained IntegrationIntent
	if err := json.Unmarshal(raw, &retained); err != nil {
		return err
	}
	if !reflect.DeepEqual(retained, intent) {
		return ErrStaleRun
	}
	_, err = confirmationProjection(ctx, tx, retained)
	return err
}

func (s *store) validateIntegrationRetrySource(ctx context.Context, tx *sql.Tx, intent IntegrationIntent, source ExecutionOperationSource) error {
	if !reflect.DeepEqual(source.Request, intent.Request) || source.Stage != DevelopmentPublish || !s.runtime.initialized {
		return ErrStaleRun
	}
	if err := requireOperationOwnerEnded(ctx, tx, source.Request.Project, source.Request.RunID); err != nil {
		return err
	}
	wanted := ExecutionResources{OperationKeys: []string{source.Operation.Key}, EffectKeys: []string{intent.Candidate.IntegrationGitTargetKey}}
	if source.RunState == "interrupted" {
		return s.validateInterruptedPublicationRetry(ctx, tx, source, wanted)
	}
	return s.validateExecutionOperationRecovery(ctx, tx, source, wanted)
}

// An interrupted publisher differs from a replayable general process: its only
// possible write is the original H→M CAS, still checked by Git. Other operations
// keep their own unresolved protection and cannot inherit this permission.
func (s *store) validateInterruptedPublicationRetry(ctx context.Context, tx *sql.Tx, source ExecutionOperationSource, wanted ExecutionResources) error {
	q, err := readOperationRecoveryClaim(ctx, tx, source.Request)
	if err != nil {
		return err
	}
	if err := validateGateStoppedResources(ctx, tx, q, q.Resources); err != nil {
		return err
	}
	if err := validateResourceCoverage(q.Resources, wanted); err != nil {
		return err
	}
	held, err := effectiveExecutionHold(ctx, tx, q.Project, q.Goal, q.Task)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	if err := validateOperationRecoveryAdmission(ctx, tx, q); err != nil {
		return err
	}
	return s.validateOperationRecoveryResources(source)
}

func settleJoinedPublication(ctx context.Context, tx *sql.Tx, intent IntegrationIntent) error {
	q := intent.Request
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT claim FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='publish'`, q.Project, q.RunID).Scan(&raw); err != nil {
		return err
	}
	if !matchesOperationClaim(raw, q) {
		return ErrStaleRun
	}
	if err := authenticateOperationOrigin(ctx, tx, q, raw); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE flow_execution_operations SET state='settled' WHERE project=? AND run_id=? AND operation_id='publish' AND claim=?`, q.Project, q.RunID, raw)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return ErrStaleRun
	}
	return nil
}
