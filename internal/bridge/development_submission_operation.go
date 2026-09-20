package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) acceptSubmissionReceipt(ctx context.Context, source flow.ExecutionOperationSource) (bool, error) {
	q := source.Request
	submission, result, digest, found, err := a.store.ReadImplementationSubmissionResult(ctx, q.RunID)
	if err != nil || !found {
		return found, err
	}
	if submission.Project != string(q.Project) || submission.Goal != string(q.Goal) || submission.Task != string(q.Task) || submission.Node != string(q.Node) {
		return true, studio.ErrConflict
	}
	m, err := a.store.NodeRunManifest(ctx, string(q.Project), q.RunID)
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
		return true, err
	}
	normalized, err = completeDevelopmentSubmission(normalized, q, source.Stage, submission, source.Material)
	if err != nil {
		return true, err
	}
	_, err = a.root.flow.AcceptExecutionOperationResult(ctx, source, digest, normalized, "")
	return true, err
}
