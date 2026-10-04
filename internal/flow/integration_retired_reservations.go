package flow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
)

// Retired rounds keep their exact effect fences until the original writers end.
// Releasing scheduling ownership neither accepts their results nor changes Task progress.
func settleRetiredIntegrationReservations(ctx context.Context, tx *sql.Tx, rt *runtimeState, project ProjectKey, task TaskID) error {
	commands, err := retiredIntegrationSettlementSources(ctx, tx, project, task)
	if err != nil {
		return err
	}
	for _, c := range commands {
		var e IntegrationEntry
		err := tx.QueryRowContext(ctx, "SELECT identity,integration_git_target_key,reserved FROM flow_integration_queue WHERE project=? AND identity=? AND workflow_id=?", project, c.Reservation, c.ExpectedWorkflowRun).Scan(&e.Identity, &e.IntegrationGitTargetKey, &e.Reserved)
		if err != nil {
			return err
		}
		if !e.Reserved {
			continue
		}
		e.Project = project
		g, err := readWorkflowSpecification(ctx, tx, project, c.ExpectedWorkflowRun)
		if err != nil {
			return err
		}
		out, err := integrationReservationEffects(ctx, tx, rt, e, g)
		if errors.Is(err, ErrIntegrationSettlement) {
			continue
		}
		if err != nil {
			return err
		}
		if !out.Released {
			continue
		}
		if err = persistIntegrationReservationSettlement(ctx, tx, project, e, c.SourceRun, out); err != nil {
			return err
		}
		digest := commandDigest("integration_reservation_settlement", c)
		if err = persistCommand(ctx, tx, project, c.CommandID, e.Identity, c.SourceRun, digest, out); err != nil {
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
 ORDER BY r.execution_sequence DESC`, project, task)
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

// A reservation protects its round's live executors and the same physical target.
// Unrelated investigations in that Workflow are not target writers.
func integrationWriterLive(ctx context.Context, tx *sql.Tx, rt *runtimeState, e IntegrationEntry) (bool, error) {
	if rt == nil || !rt.initialized {
		return false, ErrRuntimeUnavailable
	}
	owners := make(map[ExecutionClaim]bool)
	for owner, resources := range rt.liveExecutions {
		if slices.Contains(resources.EffectKeys, e.IntegrationGitTargetKey) {
			return true, nil
		}
		owners[owner] = true
	}
	for owner, operation := range rt.liveOperations {
		if operation.Key == e.IntegrationGitTargetKey {
			return true, nil
		}
		owners[ExecutionClaim{Project: owner.Project, RunID: owner.RunID}] = true
	}
	for owner := range owners {
		if owner.Project != e.Project {
			continue
		}
		q, err := readRecordedExecutionClaim(ctx, tx, owner.Project, owner.RunID)
		if err != nil {
			return false, err
		}
		if q.Integration != nil && q.Integration.Identity == e.Identity {
			return true, nil
		}
	}
	return false, nil
}
