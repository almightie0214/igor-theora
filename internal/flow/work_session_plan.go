package flow

import (
	"context"
	"database/sql"
)

// WorkSessionPlan is authenticated owner data for planning resource coverage.
// Request has no RunID/token and cannot execute. Claim still rechecks the graph,
// inputs, predecessor state and all physical resources in its own transaction.
type WorkSessionPlan struct {
	Request  ExecutionRequest
	Material ClaimMaterial
}

func (r Root) PlanWorkSession(ctx context.Context, project ProjectKey, goal GoalID, node WorkID) (out WorkSessionPlan, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if !r.store.runtime.initialized {
			return ErrRuntimeUnavailable
		}
		s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal})
		if err != nil {
			return err
		}
		r.store.runtime.observeRetries(&s)
		observation, err := readWorkObservation(ctx, tx, ExecutionRequest{Project: project})
		if err != nil {
			return err
		}
		work, err := planWorkRequirement(ctx, tx, s, node, observation)
		out.Request, out.Material = work.Request, work.Material
		return err
	})
	return out, err
}

func planWorkRequest(s DecisionSnapshot, node WorkID) (ExecutionRequest, error) {
	if s.Units[node].State != WorkPending {
		return ExecutionRequest{}, sql.ErrNoRows
	}
	for _, task := range s.Bundle.Tasks {
		for _, n := range task.Workflow.Units {
			if n.ID != node {
				continue
			}
			d, err := incomingDecision(task.Workflow, n, s.Units, s.Bundle.Project)
			if err != nil {
				return ExecutionRequest{}, err
			}
			if len(d.Reasons) != 0 || len(d.Inputs) != len(n.Inputs) {
				return ExecutionRequest{}, sql.ErrNoRows
			}
			return ExecutionRequest{Project: s.Bundle.Project, Goal: s.Bundle.ID, Task: task.ID, WorkUnit: node, TaskGraph: s.Bundle.Graph, WorkflowRun: task.Workflow.WorkflowRun, ExecutorKey: n.ExecutorKey, Inputs: d.Inputs, Policy: *n.Policy}, nil
		}
	}
	return ExecutionRequest{}, ErrNotFound
}
