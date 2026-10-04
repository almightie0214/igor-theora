package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrIntegrationSettlement = errors.New("integration_reservation_settlement_rejected")

// SettleIntegrationReservationCommand identifies a parked round, not caller-asserted
// effect safety. Flow reads descendants, retained Run resources and intents in the
// same transaction as release. It never reconciles an external effect itself.
type SettleIntegrationReservationCommand struct {
	Project                           ProjectKey
	CommandID, Reservation, SourceRun string
	ExpectedWorkflowRun               string
}

type IntegrationReservationReceipt struct {
	Reservation       string
	Released          bool
	TargetQuarantined bool
	Quarantined       []IntegrationResourceEvidence
}

type IntegrationResourceEvidence struct {
	RunID     string
	Resources ExecutionResources
}

// SettleIntegrationReservation releases scheduling ownership only. Historical
// results, unknown resource leases, provider slots and publication authority are
// unchanged. A sealed receipt can be replayed after restart or a new owner claim.
func (r Root) SettleIntegrationReservation(ctx context.Context, c SettleIntegrationReservationCommand) (IntegrationReservationReceipt, error) {
	var out IntegrationReservationReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	if !validIntegrationKey(c.Reservation) || !validIntegrationKey(c.SourceRun) {
		return out, ErrIntegrationSettlement
	}
	digest := commandDigest("integration_reservation_settlement", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		e, q, g, err := integrationSettlementSource(ctx, tx, c)
		if err != nil {
			return err
		}
		out, err = integrationReservationEffects(ctx, tx, e, g)
		if err != nil {
			return err
		}
		if err = persistIntegrationReservationSettlement(ctx, tx, c.Project, e, q.RunID, out); err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, e.Identity, c.SourceRun, digest, out)
	})
	if err != nil {
		return IntegrationReservationReceipt{}, err
	}
	return out, nil
}

func persistIntegrationReservationSettlement(ctx context.Context, tx *sql.Tx, project ProjectKey, e IntegrationEntry, sourceRun string, out IntegrationReservationReceipt) error {
	if out.Released {
		if _, err := tx.ExecContext(ctx, "INSERT INTO flow_integration_releases(reservation,source_run,evidence) VALUES(?,?,?)", e.Identity, sourceRun, canonicalJSON(out)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE flow_integration_queue SET reserved=0 WHERE identity=?", e.Identity); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)", project, e.Identity, sourceRun, canonicalJSON(out))
	return err
}

func settleConflictReservation(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification) (IntegrationReservationReceipt, error) {
	c := SettleIntegrationReservationCommand{Project: n.Project, Reservation: n.Reservation, SourceRun: n.RunID, ExpectedWorkflowRun: n.WorkflowRun}
	e, q, g, err := integrationSettlementSource(ctx, tx, c)
	if err != nil {
		return IntegrationReservationReceipt{}, err
	}
	out, err := integrationReservationEffects(ctx, tx, e, g)
	if err != nil {
		return IntegrationReservationReceipt{}, err
	}
	if err = persistIntegrationReservationSettlement(ctx, tx, n.Project, e, q.RunID, out); err != nil {
		return IntegrationReservationReceipt{}, err
	}
	return out, nil
}

func integrationSettlementSource(ctx context.Context, tx *sql.Tx, c SettleIntegrationReservationCommand) (IntegrationEntry, ExecutionRequest, WorkflowSpecification, error) {
	var e IntegrationEntry
	q := ExecutionRequest{Project: c.Project, RunID: c.SourceRun}
	var g WorkflowSpecification
	err := tx.QueryRowContext(ctx, `SELECT identity,integration_git_target_key,goal_id,task_id,workflow_id,prepare_work,branch_id,round,reserved FROM flow_integration_queue WHERE identity=? AND project=?`, c.Reservation, c.Project).Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Goal, &e.Task, &e.WorkflowRun, &e.Prepare, &e.BranchID, &e.Round, &e.Reserved)
	if err != nil {
		return e, q, g, err
	}
	e.Project = c.Project
	q.Goal, q.Task = e.Goal, e.Task
	if err = loadWorkflowAttempt(ctx, tx, &q); err != nil {
		return e, q, g, err
	}
	if !e.Reserved || q.WorkflowRun != e.WorkflowRun || q.WorkflowRun != c.ExpectedWorkflowRun {
		return e, q, g, ErrIntegrationSettlement
	}
	g, err = readWorkflowSpecification(ctx, tx, q.Project, q.WorkflowRun)
	if err != nil {
		return e, q, g, err
	}
	binding, found := developmentBinding(g, q.WorkUnit)
	if !found || !integrationStage(binding.Stage) || binding.BranchID != e.BranchID || binding.Round != e.Round {
		return e, q, g, ErrIntegrationSettlement
	}
	parked, err := integrationSettlementParked(ctx, tx, q)
	if err == nil && !parked {
		err = ErrIntegrationSettlement
	}
	return e, q, g, err
}

func integrationReservationEffects(ctx context.Context, tx *sql.Tx, e IntegrationEntry, g WorkflowSpecification) (IntegrationReservationReceipt, error) {
	out := IntegrationReservationReceipt{Reservation: e.Identity, Released: true}
	var unknownIntent bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_integration_intents i LEFT JOIN flow_integration_settlements s ON s.intent=i.identity WHERE i.reservation=? AND s.intent IS NULL)`, e.Identity).Scan(&unknownIntent)
	if err != nil {
		return out, err
	}
	out.TargetQuarantined = unknownIntent
	// Include all history and ordinary descendants, not just managed template Units.
	// An active descendant must stop first; a terminal unknown keeps its exact leases.
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.state,COALESCE(r.result,o.result),COALESCE(r.result_digest,o.result_digest),x.resources,
 (r.state='interrupted' AND r.replay_class=? AND x.run_id IS NULL
 AND NOT EXISTS(SELECT 1 FROM flow_claims s WHERE s.project=r.project AND s.run_id=r.id))
 FROM flow_execution_records r LEFT JOIN flow_execution_resources x ON x.project=r.project AND x.run_id=r.id
 LEFT JOIN flow_execution_observations o ON o.project=r.project AND o.run_id=r.id
 WHERE r.project=? AND r.workflow_id=? ORDER BY r.id`, ReplaySideEffectFree, e.Project, g.WorkflowRun)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		var result, resultDigest, resources []byte
		var recoveredSafe bool
		if err := rows.Scan(&id, &state, &result, &resultDigest, &resources, &recoveredSafe); err != nil {
			return out, err
		}
		if err := integrationReservationWriterEnded(ctx, tx, e.Project, id, state); err != nil {
			return out, err
		}
		// Recovery atomically marks interrupted and removes the exact slot (and
		// its resources) only for side-effect-free Runs without unresolved calls.
		// No result is written for that transition; retained fences still win.
		if len(result) == 0 && recoveredSafe {
			continue
		}
		confirmed, err := executionRecoveryConfirmed(ctx, tx, e.Project, id, resultDigest)
		if err != nil {
			return out, err
		}
		scope, settled, err := integrationRunEffectScope(result, resources, confirmed)
		if err != nil {
			return out, err
		}
		if settled {
			continue
		}
		out.Quarantined = append(out.Quarantined, IntegrationResourceEvidence{RunID: id, Resources: scope})
		// Missing scope is not proof that the target was untouched.
		if len(scope.WritePaths)+len(scope.EffectKeys) == 0 || sortContains(scope.EffectKeys, e.IntegrationGitTargetKey) {
			out.TargetQuarantined = true
		}
	}
	out.Released = !out.TargetQuarantined
	return out, rows.Err()
}

func integrationReservationWriterEnded(ctx context.Context, tx *sql.Tx, project ProjectKey, run, state string) error {
	if state == "running" {
		return ErrIntegrationSettlement
	}
	if state != "observed" {
		return nil
	}
	err := ownerGateEffectsSettled(ctx, tx, ExecutionRequest{Project: project, RunID: run})
	if errors.Is(err, ErrIntegrationReconciliationRequired) {
		return ErrIntegrationSettlement
	}
	return err
}

// Interpret original result and separately confirmed owner evidence without
// modifying historical result bytes. Unknown effects retain their declared scope.
func integrationRunEffectScope(result, resources []byte, confirmed bool) (ExecutionResources, bool, error) {
	var scope ExecutionResources
	if confirmed {
		return scope, true, nil
	}
	var c SettleCommand
	if len(result) > 0 {
		if err := json.Unmarshal(result, &c); err != nil {
			return scope, false, err
		}
	}
	if c.EffectState == "settled" {
		return scope, true, nil
	}
	if len(resources) > 0 {
		if err := json.Unmarshal(resources, &scope); err != nil {
			return scope, false, err
		}
	}
	return scope, false, nil
}
