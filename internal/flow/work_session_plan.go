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

func (r Root) PlanWorkSession(ctx context.Context, project ProjectKey, goal GoalID, node NodeID) (out WorkSessionPlan, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		s, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal}, r.store.runtime.policy.Capacity)
		if err != nil {
			return err
		}
		out.Request, err = planWorkRequest(s, node)
		if err != nil {
			return err
		}
		if err = loadContinuation(ctx, tx, &out.Request); err != nil {
			return err
		}
		material, err := readClaimDefinition(ctx, tx, out.Request)
		if err != nil {
			return err
		}
		out.Material, err = readClaimInputs(ctx, tx, out.Request, material)
		return err
	})
	return out, err
}

func planWorkRequest(s DecisionSnapshot, node NodeID) (ExecutionRequest, error) {
	if s.Nodes[node].State != NodePending {
		return ExecutionRequest{}, sql.ErrNoRows
	}
	for _, task := range s.Bundle.Tasks {
		for _, n := range task.Graph.Nodes {
			if n.ID != node {
				continue
			}
			d, err := incomingDecision(task.Graph, n, s.Nodes, s.Bundle.Project)
			if err != nil {
				return ExecutionRequest{}, err
			}
			if len(d.Reasons) != 0 || len(d.Inputs) != len(n.Inputs) {
				return ExecutionRequest{}, sql.ErrNoRows
			}
			return ExecutionRequest{Project: s.Bundle.Project, Goal: s.Bundle.ID, Task: task.ID, Node: node, TaskGraph: s.Bundle.Graph, ExecutionGraph: task.Graph.Revision, ExecutorKey: n.ExecutorKey, Inputs: d.Inputs}, nil
		}
	}
	return ExecutionRequest{}, ErrNotFound
}
