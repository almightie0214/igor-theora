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
		return found, nil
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
	if _, err = studio.PreserveWorkflowTree(ctx, w, q.WorkflowRun, q.ContextKey, q.RunID, submission.SourceHead, submission.ProspectiveTree, a.operationRecoveryLease(source, b, w.Origin)); err != nil {
		return err
	}
	_, err = a.acceptSubmissionReceipt(ctx, source)
	return err
}
