package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Reconciliation consumes only owner-preserved results. Flow holds the current
// Start boundary while Studio checks its original loop owner and cursor.
func (s *developmentSession) reconcileStoppedTaskCompletion(ctx context.Context, c flow.TaskCompletionRecoveryCommand, binding studio.WorkRecoveryBinding) (studio.WorkRecoveryEvidence, *flow.StoppedProcessContinuationEvidence, error) {
	var proof *flow.StoppedProcessContinuationEvidence
	evidence, err := s.rt.agents.store.ReconcileStoppedWork(ctx, binding, func(ctx context.Context, stopped studio.StoppedWorkEvidence, apply func() error) error {
		observed, err := s.stoppedTaskCompletionProof(ctx, c, stopped)
		if err != nil {
			return err
		}
		if err = s.rt.root.flow.GuardTaskCompletionRecovery(ctx, c, observed, apply); err != nil {
			return err
		}
		proof = &observed
		return nil
	})
	if errors.Is(err, studio.ErrConflict) {
		err = errors.Join(flow.ErrExecutionResumeBlocked, err)
	}
	if err == nil && (proof == nil || evidence.Stopped == nil || evidence.Continuation == nil || evidence.FreshEligible) {
		err = flow.ErrExecutionResumeBlocked
	}
	return evidence, proof, err
}

func (s *developmentSession) stoppedTaskCompletionProof(ctx context.Context, c flow.TaskCompletionRecoveryCommand, stopped studio.StoppedWorkEvidence) (flow.StoppedProcessContinuationEvidence, error) {
	out := flow.StoppedProcessContinuationEvidence{SourceRun: c.SourceRun, ResultDigest: c.ResultDigest}
	if stopped.Owner.Project != string(c.Project) || stopped.Owner.RunID != c.SourceRun || len(stopped.Processes) == 0 {
		return out, flow.ErrExecutionResumeBlocked
	}
	for _, process := range stopped.Processes {
		id := "process-" + string(stopped.Run) + "-" + process.Call
		source, err := s.rt.root.flow.ReadExecutionOperationSource(ctx, c.Project, c.SourceRun, id)
		if err != nil {
			return out, err
		}
		q := source.Request
		if q.Goal != c.Goal || q.Task != c.Task || q.WorkUnit != c.SourceWork || q.Epoch != stopped.Owner.Epoch || q.ClaimToken != stopped.Owner.ClaimToken {
			return out, flow.ErrExecutionResumeBlocked
		}
		out.Operations = append(out.Operations, flow.StoppedProcessOperation{OperationID: id, Key: source.Operation.Key, Receipt: process.ReceiptDigest})
	}
	return out, nil
}
