package bridge

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Translate only the fields Studio consumes. Flow-owned resource reservations
// and integration authority intentionally remain outside this projection.
func studioClaimRequest(q flow.ExecutionRequest, material flow.ClaimMaterial) (studio.NodeRunRequest, error) {
	taskGraph, err := studioClaimJSON("task graph", q.TaskGraph)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	executionGraph, err := studioClaimJSON("execution graph", q.ExecutionGraph)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	inputs, err := studioClaimJSON("input bindings", q.Inputs)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	policy, err := studioClaimJSON("retry policy", q.Policy)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	executionPolicy, err := studioClaimJSON("execution policy", q.ExecutionPolicy)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	claimMaterial, err := studioTaskMaterial(material)
	if err != nil {
		return studio.NodeRunRequest{}, err
	}
	request := studio.NodeRunRequest{
		WorkflowRun: q.WorkflowRun, WorkUnit: q.WorkUnit, SessionPurpose: q.SessionPurpose, SessionSourceRun: q.SessionSourceRun,
		Material:        claimMaterial,
		Project:         string(q.Project),
		Goal:            string(q.Goal),
		Task:            string(q.Task),
		Node:            string(q.Node),
		RunID:           q.RunID,
		Ordinal:         q.Ordinal,
		Epoch:           q.Epoch,
		ClaimToken:      q.ClaimToken,
		TaskGraph:       taskGraph,
		ExecutionGraph:  executionGraph,
		ExecutorKey:     q.ExecutorKey,
		Inputs:          inputs,
		Policy:          policy,
		ScopeRevision:   q.ScopeRevision,
		ExecutionPolicy: executionPolicy,
		ReplayClass:     string(q.ReplayClass),
		ReplacedRuns:    q.ReplacedRuns,
		ContinuationRun: q.ContinuationRun,
		Checkpoint:      q.Checkpoint,
		RemainingWork:   q.RemainingWork,
		BudgetReference: q.BudgetReference,
	}
	if q.FreshRecovery != nil {
		binding := studioRecoveryBinding(*q.FreshRecovery)
		request.FreshRecovery = &binding
	}
	return studio.CaptureNodeRunRequest(request)
}

func studioRecoveryBinding(b flow.WorkRecoveryBinding) studio.WorkRecoveryBinding {
	out := studio.WorkRecoveryBinding{Project: b.Project, Goal: b.Goal, Task: b.Task, SourceNode: b.SourceNode, SourceRun: b.SourceRun, DecisionID: b.DecisionID}
	for _, source := range b.Sources {
		out.Sources = append(out.Sources, studio.WorkRecoverySource{Node: source.Node, Runs: slices.Clone(source.Runs)})
	}
	return out
}

func studioTaskMaterial(material flow.ClaimMaterial) (*studio.TaskMaterial, error) {
	node, err := studioClaimJSON("node material", material.Node)
	if err != nil {
		return nil, err
	}
	inputs := make(map[string]studio.InputMaterial, len(material.Inputs))
	for port, input := range material.Inputs {
		binding, err := studioClaimJSON("input material binding "+port, input.Binding)
		if err != nil {
			return nil, err
		}
		inputs[port] = studio.InputMaterial{Binding: binding, Digest: input.Digest, Payload: input.Payload, Sources: input.Sources}
	}
	return &studio.TaskMaterial{GoalObjective: material.GoalObjective, TaskObjective: material.TaskObjective, Node: node, Inputs: inputs}, nil
}

func studioClaimJSON(field string, value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode Flow %s: %w", field, err)
	}
	return raw, nil
}
