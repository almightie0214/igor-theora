package bridge

import (
	"context"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) acceptSubmissionReceipt(ctx context.Context, source flow.ExecutionOperationSource) (bool, error) {
	q := source.Request
	submission, result, digest, found, err := a.store.ReadImplementationSubmissionResult(ctx, q.RunID)
	if err != nil || !found {
		if err != nil {
			return found, fmt.Errorf("read sealed submission: %w", err)
		}
		return a.confirmAbsentSubmission(ctx, source)
	}
	if submission.Project != string(q.Project) || submission.Goal != string(q.Goal) || submission.Task != string(q.Task) || submission.WorkUnit != string(q.WorkUnit) {
		return true, studio.ErrConflict
	}
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID)
	if err != nil {
		return true, err
	}
	contract, err := flow.DevelopmentContract(source.Stage)
	if err != nil || len(contract.Outputs) != 1 || len(contract.Outcomes) == 0 {
		return true, flow.ErrDevelopmentContract
	}
	b := AgentBinding{Output: contract.Outputs[0], Outcome: string(contract.Outcomes[0])}
	normalized, err := normalizeAgentResult(q, m, result, b, nil)
	if err != nil {
		return true, fmt.Errorf("normalize sealed submission: %w", err)
	}
	w, err := a.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return true, fmt.Errorf("read sealed workspace: %w", err)
	}
	normalized, err = a.completePreservedSubmission(ctx, normalized, q, source.Stage, submission, source.Material, m, w, result)
	if err != nil {
		return true, err
	}
	_, err = a.root.flow.AcceptExecutionOperationResult(ctx, source, digest, normalized, "")
	return true, err
}

func (a *agentRuntime) confirmAbsentSubmission(ctx context.Context, source flow.ExecutionOperationSource) (bool, error) {
	// A running takeover reuses its operation identity. Absence alone cannot
	// complete that operation or authorize redispatch; only the suspended
	// submission-failure path continues through a fresh Flow attempt.
	if source.RunState != "suspended" {
		return false, studio.ErrGitOwnerUnknown
	}
	q := source.Request
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID)
	if err != nil {
		return false, err
	}
	w, err := a.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return false, err
	}
	digest, err := a.store.AbsentImplementationSubmissionDigest(ctx, m, w, q.WorkflowRun, q.ContextKey)
	if err != nil {
		return false, err
	}
	command := flow.ConfirmExecutionOperationCommand{Project: q.Project, CommandID: source.Operation.ID + "-" + q.RunID + "-not-started", RunID: q.RunID, Operation: source.Operation, Receipt: digest, NotStarted: true, Source: &source}
	_, err = a.root.flow.ConfirmExecutionOperation(ctx, command)
	return err == nil, err
}

func (a *agentRuntime) reconcileSubmissionPreservation(ctx context.Context, source flow.ExecutionOperationSource, b AgentBinding) error {
	q := source.Request
	submission, _, _, found, err := a.store.ReadImplementationSubmissionResult(ctx, q.RunID)
	if err != nil || !found {
		return err
	}
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID)
	if err != nil {
		return err
	}
	w, err := a.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return err
	}
	if err = a.withDevelopmentRecovery(ctx, source, func() error {
		_, nativeErr := studio.PreserveWorkflowTree(ctx, w, q.WorkflowRun, q.ContextKey, q.RunID, submission.SourceHead, submission.ProspectiveTree, a.operationRecoveryLease(source, b, w.Origin))
		return nativeErr
	}); err != nil {
		return err
	}
	_, err = a.acceptSubmissionReceipt(ctx, source)
	return err
}
