package flow

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

var ErrTaskCompletionAnalysisActive = errors.New("task_completion_analysis_active")

// Only source-owned development descendants and exact exhausted investigations
// may retire. Accepted consumers and active work remain protected.
func taskCompletionClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, noSend bool) ([]WorkID, error) {
	retired, err := taskCompletionRetiredInvestigations(ctx, tx, q, g)
	if err != nil {
		return nil, err
	}
	closure := append([]WorkID{q.WorkUnit}, retired...)
	for i := 0; i < len(closure); i++ {
		for _, edge := range g.Requirements {
			if edge.From == closure[i] && !slices.Contains(closure, edge.To) {
				closure = append(closure, edge.To)
			}
		}
	}
	if err := validateRestartClosure(ctx, tx, q, g, closure, noSend); err != nil {
		return nil, err
	}
	slices.Sort(closure)
	return closure, nil
}

// Fresh and continuation paths share the exact same analysis retirement
// boundary. Accepted evidence never enters either replacement list.
func taskCompletionRetiredInvestigations(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification) ([]WorkID, error) {
	var retired []WorkID
	for _, node := range g.Units {
		if node.Investigation != nil && node.Investigation.Source.Run == q.RunID {
			retire, err := restartInvestigationDisposition(ctx, tx, q, node)
			if err != nil {
				return nil, err
			}
			if retire {
				retired = append(retired, node.ID)
			}
		}
	}
	return retired, nil
}

func validateRestartClosure(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, closure []WorkID, noSend bool) error {
	source, _ := developmentBinding(g, q.WorkUnit)
	for _, id := range closure {
		if binding, ok := developmentBinding(g, id); ok {
			if binding.Retired || binding.BranchID != source.BranchID || binding.Round != source.Round {
				return ErrDevelopmentExpansion
			}
		} else if g.Development != nil && !restartAnalysisNode(g, id, q.RunID) {
			return ErrDevelopmentExpansion
		}
		if err := validateRestartNode(ctx, tx, q, g, id, noSend && id == q.WorkUnit); err != nil {
			return err
		}
	}
	return nil
}

func restartAnalysisNode(g WorkflowSpecification, id WorkID, run string) bool {
	for _, node := range g.Units {
		if node.ID == id {
			return node.Investigation != nil && node.Investigation.Source.Run == run
		}
	}
	return false
}

func restartInvestigationDisposition(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node WorkUnit) (bool, error) {
	source := node.Investigation.Source
	if source.Project != q.Project || source.Goal != q.Goal || source.Task != q.Task || source.WorkUnit != q.WorkUnit {
		return false, ErrDevelopmentExpansion
	}
	item, err := readInvestigation(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return false, err
	}
	if item.Analysis == nil || item.Source.ResultDigest != source.ResultDigest {
		return false, ErrDevelopmentExpansion
	}
	return restartInvestigationOutcome(ctx, tx, q, node, item)
}

func restartInvestigationOutcome(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node WorkUnit, item InvestigationQuery) (bool, error) {
	// A genuinely accepted analysis is immutable evidence. If its proposed
	// repair was rejected and diagnostics are capped, preserve it and its
	// satisfied control edge instead of fabricating a different result.
	if item.AnalysisLimitReached && recoveryAnalysisDecision(item.Decision) && item.State == WorkSucceeded {
		var state WorkState
		var accepted sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT state,accepted_run_id FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?`, q.Project, q.WorkflowRun, node.ID).Scan(&state, &accepted); err != nil {
			return false, err
		}
		if state == WorkSucceeded && accepted.String != "" {
			return false, nil
		}
	}
	return retireUnacceptedInvestigation(ctx, tx, q, node, item)
}

func retireUnacceptedInvestigation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, node WorkUnit, item InvestigationQuery) (bool, error) {
	if item.Analysis.WorkUnit != node.ID || item.Decision != nil && !recoveryAnalysisDecision(item.Decision) {
		return false, ErrDevelopmentExpansion
	}
	switch item.State {
	case WorkFailed, WorkParked:
		return true, nil
	case WorkPending:
		// Scoped Start may have resumed this parked analysis before the source
		// continuation retires its control edge. Pending alone is not evidence.
		q.WorkUnit = node.ID
		if err := tx.QueryRowContext(ctx, `SELECT id FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY execution_sequence DESC LIMIT 1`, q.Project, q.WorkflowRun, node.ID).Scan(&q.RunID); err != nil {
			return false, errors.Join(ErrDevelopmentExpansion, err)
		}
		if _, err := taskCompletionPendingResumeReceipt(ctx, tx, q); err != nil {
			return false, errors.Join(ErrDevelopmentExpansion, err)
		}
		return true, nil
	case WorkRunning:
		return false, errors.Join(ErrDevelopmentExpansion, ErrTaskCompletionAnalysisActive)
	default:
		return false, ErrDevelopmentExpansion
	}
}

func validateRestartNode(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, id WorkID, noSend bool) error {
	var state WorkState
	var accepted sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT state,accepted_run_id FROM flow_work_records WHERE project=? AND workflow_id=?  AND id=?`, q.Project, g.WorkflowRun, id).Scan(&state, &accepted); err != nil {
		return err
	}
	if accepted.String != "" || state == WorkRunning || state == WorkSucceeded {
		return ErrIntegrationReconciliationRequired
	}
	if id == q.WorkUnit && state != WorkParked && state != WorkFailed {
		if _, err := taskCompletionPendingResume(ctx, tx, q, g); err != nil {
			return err
		}
	}
	observation, err := observeDevelopmentNode(ctx, tx, q.Project, g, DevelopmentWorkBinding{ID: id}, WorkSnapshot{State: state})
	if err != nil {
		return err
	}
	if !restartEffectSettled(observation, q.RunID, noSend) {
		return ErrIntegrationReconciliationRequired
	}
	if id != q.WorkUnit && observation.RunID != "" && !restartAnalysisNode(g, id, q.RunID) {
		return ErrIntegrationReconciliationRequired
	}
	return validateRestartRunEffects(ctx, tx, q, g, id, noSend)
}

func restartEffectSettled(observation DevelopmentExpansionWork, run string, noSend bool) bool {
	return observation.EffectState == "settled" || noSend && observation.RunID == run
}

func validateRestartRunEffects(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, id WorkID, noSend bool) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=?`, q.Project, g.WorkflowRun, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var run string
		if err = rows.Scan(&run); err != nil {
			return err
		}
		if err = ownerGateEffectsSettled(ctx, tx, ExecutionRequest{Project: q.Project, RunID: run}); err != nil && !(noSend && run == q.RunID) {
			return err
		}
		var retained int
		if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?)+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, q.Project, run, q.Project, run).Scan(&retained); err != nil {
			return err
		}
		if retained != 0 {
			return ErrIntegrationReconciliationRequired
		}
	}
	return rows.Err()
}

// A completion observation records an unmet owner condition, not a sealed
// repair. Once that condition changes, the same exhausted analysis can retire.
func recoveryAnalysisDecision(decision *InvestigationDecision) bool {
	return decision != nil && (decision.Action == "revise_plan" || decision.CompletionRecovery && decision.Action == "observe")
}
