package flow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// ErrOperationContended means every blocker is a current authenticated owner.
// It is a wait observation, never permission to dispatch or release that owner.
var ErrOperationContended = errors.New("execution operation has a live owner")

// All blockers are observed in the reservation transaction. A protected owner
// always wins over live contention, irrespective of row order.
func (s *store) executionOperationAvailable(ctx context.Context, tx *sql.Tx, q ExecutionRequest, id, key string) error {
	if blocked, err := preservedSourceResourceBlocked(ctx, tx, ExecutionResources{EffectKeys: []string{key}, OperationKeys: []string{key}}); err != nil || blocked {
		if err != nil {
			return err
		}
		return ErrOperationProtected
	}
	operations, err := s.operationBlockers(ctx, tx, q, id, key)
	if err != nil {
		return err
	}
	static := s.staticOperationBlockers(ctx, tx, q, key)
	if static != nil && !errors.Is(static, ErrOperationContended) {
		return static
	}
	if operations || errors.Is(static, ErrOperationContended) {
		return ErrOperationContended
	}
	return nil
}

func (s *store) operationBlockers(ctx context.Context, tx *sql.Tx, q ExecutionRequest, id, key string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.project,o.run_id,o.operation_id,o.claim,o.state
 FROM flow_execution_operations o WHERE o.effect_key=? AND (`+executionOperationLocalHold+`
 OR (? AND o.state!='settled' AND (o.operation_id LIKE 'process-%' OR o.operation_id='gate')))`, key, processExecutionOperationID(id))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	contended := false
	for rows.Next() {
		var project ProjectKey
		var run, operation, state string
		var raw []byte
		if err := rows.Scan(&project, &run, &operation, &raw, &state); err != nil {
			return false, err
		}
		var owner ExecutionRequest
		if state != "active" || json.Unmarshal(raw, &owner) != nil || owner.Project != project || owner.RunID != run {
			return false, ErrOperationProtected
		}
		if err := s.validateOperationOwner(ctx, tx, owner, key); err != nil {
			return false, errors.Join(ErrOperationProtected, err)
		}
		// Only the operation being reauthorized can exempt its own reservation.
		if project == q.Project && run == q.RunID && operation == id && bytes.Equal(raw, canonicalJSON(q)) {
			continue
		}
		contended = true
	}
	return contended, rows.Err()
}

func (s *store) staticOperationBlockers(ctx context.Context, tx *sql.Tx, q ExecutionRequest, key string) error {
	var preserved bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_development_handoffs h,json_each(h.resources,'$.EffectKeys') e WHERE h.claimed_run IS NULL AND e.value=?)`, key).Scan(&preserved); err != nil {
		return err
	}
	if preserved {
		return ErrOperationProtected
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.project,r.run_id,r.resources,c.epoch,c.claim_token
 FROM flow_execution_resources r LEFT JOIN flow_claims c ON c.project=r.project AND c.run_id=r.run_id AND c.state='active'
 WHERE (r.project!=? OR r.run_id!=?) AND EXISTS(SELECT 1 FROM json_each(r.resources,'$.EffectKeys') e WHERE e.value=?)`, q.Project, q.RunID, key)
	if err != nil {
		return err
	}
	defer rows.Close()
	contended := false
	for rows.Next() {
		var project ProjectKey
		var run string
		var raw []byte
		var epoch sql.NullInt64
		var token sql.NullString
		if err := rows.Scan(&project, &run, &raw, &epoch, &token); err != nil {
			return err
		}
		if !epoch.Valid || !token.Valid {
			return ErrOperationProtected
		}
		owner, err := readRecordedExecutionClaim(ctx, tx, project, run, epoch.Int64, token.String)
		if err != nil {
			return errors.Join(ErrOperationProtected, err)
		}
		if !bytes.Equal(raw, canonicalJSON(owner.Resources)) {
			return ErrOperationProtected
		}
		if err := s.validateOperationOwner(ctx, tx, owner, key); err != nil {
			return errors.Join(ErrOperationProtected, err)
		}
		contended = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if contended {
		return ErrOperationContended
	}
	return nil
}

func (s *store) validateOperationOwner(ctx context.Context, tx *sql.Tx, q ExecutionRequest, key string) error {
	if err := s.validateOperationClaim(ctx, tx, q); err != nil {
		return err
	}
	if err := validateResourceCoverage(q.Resources, ExecutionResources{OperationKeys: []string{key}}); err != nil {
		return err
	}
	var resources []byte
	if err := tx.QueryRowContext(ctx, `SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&resources); err != nil {
		return err
	}
	if !bytes.Equal(resources, canonicalJSON(q.Resources)) {
		return ErrStaleRun
	}
	return nil
}

func (s *store) validateOperationClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	if err := s.validateExecutionClaim(ctx, tx, ExecutionClaim{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
		return err
	}
	if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	scope, current, err := currentExecutionScope(ctx, tx, q.Project)
	if err != nil {
		return err
	}
	if !current || !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
		return ErrExecutionHeld
	}
	return nil
}
