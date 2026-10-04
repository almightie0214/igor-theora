package flow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Retired rounds keep their exact effect fences until the original writers end.
// Releasing scheduling ownership neither accepts their results nor changes Task progress.
func settleRetiredIntegrationReservations(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID) error {
	commands, err := retiredIntegrationSettlementSources(ctx, tx, project, task)
	if err != nil {
		return err
	}
	for _, c := range commands {
		e, q, g, err := integrationSettlementSource(ctx, tx, c)
		if errors.Is(err, ErrIntegrationSettlement) {
			continue
		}
		if err != nil {
			return err
		}
		out, err := integrationReservationEffects(ctx, tx, e, g)
		if errors.Is(err, ErrIntegrationSettlement) {
			continue
		}
		if err != nil {
			return err
		}
		if !out.Released {
			continue
		}
		if err = persistIntegrationReservationSettlement(ctx, tx, project, e, q.RunID, out); err != nil {
			return err
		}
		digest := commandDigest("integration_reservation_settlement", c)
		if err = persistCommand(ctx, tx, project, c.CommandID, e.Identity, q.RunID, digest, out); err != nil {
			return err
		}
	}
	return nil
}

func retiredIntegrationSettlementSources(ctx context.Context, tx *sql.Tx, project ProjectKey, task TaskID) ([]SettleIntegrationReservationCommand, error) {
	rows, err := tx.QueryContext(ctx, `SELECT q.identity,q.workflow_id,r.id
 FROM flow_integration_queue q JOIN flow_current_workflows c ON c.project=q.project AND c.task_id=q.task_id
 JOIN flow_work_progress p ON p.project=q.project AND p.workflow_id=q.workflow_id
 JOIN flow_execution_records r ON r.project=p.project AND r.id=p.current_execution
 WHERE q.project=? AND q.task_id=? AND q.reserved=1 AND q.workflow_id<>c.workflow_id
 AND (p.state='parked' OR r.state='observed') ORDER BY r.execution_sequence DESC`, project, task)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var commands []SettleIntegrationReservationCommand
	for rows.Next() {
		c := SettleIntegrationReservationCommand{Project: project}
		if err = rows.Scan(&c.Reservation, &c.ExpectedWorkflowRun, &c.SourceRun); err != nil {
			return nil, err
		}
		c.CommandID = fmt.Sprintf("retired-integration-%x", commandDigest("retired_integration", c))
		commands = append(commands, c)
	}
	return commands, rows.Err()
}
