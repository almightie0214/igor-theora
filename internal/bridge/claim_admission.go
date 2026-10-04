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
func studioClaimRequest(q flow.ExecutionRequest, material flow.ClaimMaterial) (studio.WorkExecutionRequest, error) {
	taskGraph, err := studioClaimJSON("task graph", q.TaskGraph)
	if err != nil {
		return studio.WorkExecutionRequest{}, err
	}
	inputs, err := studioClaimJSON("input bindings", q.Inputs)
	if err != nil {
		return studio.WorkExecutionRequest{}, err
	}
	policy, err := studioClaimJSON("retry policy", q.Policy)
	if err != nil {
		return studio.WorkExecutionRequest{}, err
	}
	claimMaterial, err := studioTaskMaterial(material)
	if err != nil {
		return studio.WorkExecutionRequest{}, err
	}
	request := studio.WorkExecutionRequest{
		StartCommit:     q.StartCommit,
		PreservedSource: preservedSourceStudioBinding(q.PreservedSource),
		WorkflowRun:     q.WorkflowRun, SessionPurpose: q.SessionPurpose, ContextKey: q.ContextKey,
		ContextSourceRun: q.ContextSourceRun, WorkspaceSourceRun: q.WorkspaceSourceRun, AccountingSourceRun: q.AccountingSourceRun,
		SelectedSession: q.SelectedSession, SelectionRevision: q.SelectionRevision, SelectionCommand: q.SelectionCommand,
		SessionPreparation: q.SessionPreparation, SessionHandoffDigest: q.SessionHandoffDigest,
		Material:        claimMaterial,
		Project:         string(q.Project),
		Goal:            string(q.Goal),
		Task:            string(q.Task),
		WorkUnit:        string(q.WorkUnit),
		RunID:           q.RunID,
		Epoch:           q.Epoch,
		ClaimToken:      q.ClaimToken,
		TaskGraph:       taskGraph,
		ExecutorKey:     q.ExecutorKey,
		Inputs:          inputs,
		Policy:          policy,
		ScopeRevision:   q.ScopeRevision,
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
	if evidence := material.SubmissionRecovery; evidence != nil {
		request.SubmissionRecovery = &studio.SubmissionRecoveryEvidence{WorkflowRun: q.WorkflowRun, WorkUnit: string(q.WorkUnit), SourceRun: evidence.SourceRun, OutputContract: material.Work.Output, ResultDigest: evidence.ResultDigest, ContinuationReceipt: evidence.ContinuationReceipt, NotStartedReceipt: evidence.NotStartedReceipt}
	}
	return studio.CaptureWorkExecutionRequest(request)
}

func studioRecoveryBinding(b flow.WorkRecoveryBinding) studio.WorkRecoveryBinding {
	out := studio.WorkRecoveryBinding{Project: b.Project, Goal: b.Goal, Task: b.Task, SourceWorkUnit: b.SourceWork, SourceRun: b.SourceRun, DecisionID: b.DecisionID}
	for _, source := range b.Sources {
		out.Sources = append(out.Sources, studio.WorkRecoverySource{WorkUnit: source.WorkUnit, Runs: slices.Clone(source.Runs)})
	}
	return out
}

func studioTaskMaterial(material flow.ClaimMaterial) (*studio.TaskMaterial, error) {
	unit, err := studioClaimJSON("work material", material.WorkUnit)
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
	return &studio.TaskMaterial{GoalObjective: material.GoalObjective, TaskObjective: material.TaskObjective, WorkUnit: unit, Inputs: inputs}, nil
}

func studioClaimJSON(field string, value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode Flow %s: %w", field, err)
	}
	return raw, nil
}
