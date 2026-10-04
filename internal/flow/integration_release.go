package flow

import (
	"context"
	"database/sql"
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
// results, original resource declarations and publication authority are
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
		out, err = integrationReservationEffects(ctx, tx, &r.store.runtime, e, g)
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

func settleConflictReservation(ctx context.Context, tx *sql.Tx, rt *runtimeState, n IntegrationConflictNotification) (IntegrationReservationReceipt, error) {
	c := SettleIntegrationReservationCommand{Project: n.Project, Reservation: n.Reservation, SourceRun: n.RunID, ExpectedWorkflowRun: n.WorkflowRun}
	e, q, g, err := integrationSettlementSource(ctx, tx, c)
	if err != nil {
		return IntegrationReservationReceipt{}, err
	}
	out, err := integrationReservationEffects(ctx, tx, rt, e, g)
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

// This is a physical writer check, not an interpretation of historical outcomes.
// Every caller, including observed-result settlement, must supply the live owner.
func integrationReservationEffects(ctx context.Context, tx *sql.Tx, rt *runtimeState, e IntegrationEntry, g WorkflowSpecification) (IntegrationReservationReceipt, error) {
	if e.IntegrationGitTargetKey == "" {
		if err := tx.QueryRowContext(ctx, `SELECT integration_git_target_key FROM flow_integration_queue WHERE project=? AND identity=?`, e.Project, e.Identity).Scan(&e.IntegrationGitTargetKey); err != nil {
			return IntegrationReservationReceipt{}, err
		}
	}
	live, err := integrationWriterLive(ctx, tx, rt, e)
	if err != nil {
		return IntegrationReservationReceipt{}, err
	}
	if live {
		return IntegrationReservationReceipt{}, ErrIntegrationSettlement
	}
	return IntegrationReservationReceipt{Reservation: e.Identity, Released: true}, nil
}
