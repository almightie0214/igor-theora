package flow

import (
	"context"
	"database/sql"
	"encoding/json"
)

func validateDevelopmentInitial(b GoalBundle) error {
	for _, task := range b.Tasks {
		for _, node := range task.Workflow.Units {
			if node.Investigation != nil || node.InvestigationContinuation != nil || node.ReviewTriage != nil || node.PrerequisiteWork != nil || node.PrerequisiteContinuation != nil {
				return ErrConflictAnalysis
			}
		}
		if task.Workflow.Development == nil {
			continue
		}
		for _, n := range task.Workflow.Development.Units {
			if n.Retired || n.Round != 1 {
				return ErrDevelopmentExpansion
			}
		}
	}
	return nil
}

// PlanDevelopment is a read-only diagnostic and adversarial-test seam. Normal
// execution uses SettleDevelopmentResult so replay detection and fresh planning
// share the kernel transaction.
func (r Root) PlanDevelopment(ctx context.Context, c SettleCommand) (DevelopmentExpansionPlan, error) {
	var plan DevelopmentExpansionPlan
	if r.store == nil {
		return plan, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		q, node, err := r.store.settlementRun(ctx, tx, c)
		if err != nil {
			return err
		}
		if node.ReviewTriage != nil {
			application, err := planCorrectionAssignmentExpansion(ctx, tx, q, c)
			if err == nil {
				plan = application.Plan
			}
			return err
		}
		_, _, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
		if err != nil {
			return err
		}
		plan, err = PlanDevelopmentExpansion(DevelopmentExpansionRequest{Workflow: snapshot, Source: q.WorkUnit, Result: c})
		return err
	})
	return plan, err
}

func loadDevelopmentSnapshot(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (GoalBundle, WorkflowSpecification, DevelopmentExpansionSnapshot, error) {
	s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal})
	var graph WorkflowSpecification
	var snapshot DevelopmentExpansionSnapshot
	if err != nil {
		return s.Bundle, graph, snapshot, err
	}
	for _, task := range s.Bundle.Tasks {
		if task.ID == q.Task {
			graph = task.Workflow
		}
	}
	if graph.Development == nil {
		return s.Bundle, graph, snapshot, ErrDevelopmentExpansion
	}
	snapshot.WorkflowRun = graph.WorkflowRun
	snapshot.ReviewTriage = graph.Development.ReviewTriage
	snapshot.Required = graph.Required
	for _, binding := range graph.Development.Units {
		n, err := observeDevelopmentNode(ctx, tx, q.Project, graph, binding, s.Units[binding.ID])
		if err != nil {
			return s.Bundle, graph, snapshot, err
		}
		snapshot.Units = append(snapshot.Units, n)
	}
	snapshot.Requirements = developmentControlEdges(graph)
	return s.Bundle, graph, snapshot, nil
}

func observeDevelopmentNode(ctx context.Context, tx *sql.Tx, project ProjectKey, g WorkflowSpecification, b DevelopmentWorkBinding, state WorkSnapshot) (DevelopmentExpansionWork, error) {
	n := DevelopmentExpansionWork{ID: b.ID, Stage: b.Stage, Round: b.Round, BranchID: b.BranchID, State: state.State, EffectState: "settled"}
	// Runs remain attached to their original immutable revision. Inspect all history
	// rather than inferring safety from the current projection having no active run.
	rows, err := tx.QueryContext(ctx, `SELECT id,state,result_digest,result FROM flow_execution_records WHERE project=? AND workflow_id=? AND work_unit=? ORDER BY execution_sequence`, project, g.WorkflowRun, b.ID)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, runState string
		var digest, data []byte
		if err := rows.Scan(&id, &runState, &digest, &data); err != nil {
			return n, err
		}
		confirmed, err := executionRecoveryConfirmed(ctx, tx, project, id, digest)
		if err != nil {
			return n, err
		}
		n.RunID = id
		if len(digest) == 32 {
			copy(n.ResultDigest[:], digest)
		}
		if runState == "running" {
			n.EffectState = "unknown"
			continue
		}
		var result SettleCommand
		if len(data) == 0 {
			n.EffectState = "unknown"
			continue
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return n, err
		}
		if result.EffectState != "settled" && !confirmed {
			n.EffectState = "unknown"
		}
	}
	return n, rows.Err()
}
