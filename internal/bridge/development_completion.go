package bridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) completionSession(ctx context.Context, m studio.RunManifest) (flow.CompletionEvidence, error) {
	head, err := a.store.SessionRunHead(ctx, m.Admission.Lane.Room.Project, m.ID)
	if err != nil {
		return flow.CompletionEvidence{}, err
	}
	return flow.CompletionEvidence{Session: head.Session, LedgerRevision: head.Revision, Evidence: []string{"context:" + head.View}}, nil
}

func (a *agentRuntime) bindDevelopmentReviewCompletion(ctx context.Context, m studio.RunManifest, c *flow.SettleCommand) error {
	evidence, err := a.completionSession(ctx, m)
	if err != nil {
		return err
	}
	p := m.Admission.Review
	if p == nil {
		return studio.ErrConflict
	}
	evidence.Commit, evidence.Tree = p.Commit, p.Tree
	evidence.Evidence = append(evidence.Evidence, "candidate:"+p.Commit)
	c.Completion = &evidence
	return nil
}

func (a *agentRuntime) completeDevelopmentReview(ctx context.Context, c flow.SettleCommand, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial, m studio.RunManifest, result studio.LoopResult) (flow.SettleCommand, error) {
	if err := a.bindDevelopmentReviewCompletion(ctx, m, &c); err != nil {
		return c, err
	}
	gate := reviewerGateEvidence(m.Admission.Review)
	current, err := a.developmentLearningCandidates(ctx, b.Development.GitRepository, material)
	if err == nil {
		gate.LearningCandidates = flowLearningCandidates(current)
	} else {
		gate.LearningCandidates = nil
	}
	return flow.CompleteDevelopmentReviewResult(c, q, gate, flow.DevelopmentReviewSubmission{Contract: result.Output.Contract, Verdict: result.Output.Verdict, Findings: result.Output.Findings, LearningDecisions: flowLearningDecisions(result.Output.LearningDecisions)})
}

func (a *agentRuntime) completePreservedSubmission(ctx context.Context, c flow.SettleCommand, q flow.ExecutionRequest, stage flow.DevelopmentStage, submission studio.ImplementationSubmission, material flow.ClaimMaterial, m studio.RunManifest, w studio.WorktreeReceipt, result studio.LoopResult) (flow.SettleCommand, error) {
	preserved, err := studio.ReadWorkflowPreservation(ctx, w, q.WorkflowRun, q.ContextKey, q.RunID)
	if err != nil || preserved.Tree != submission.ProspectiveTree {
		return c, fmt.Errorf("read submission preservation: %w", errors.Join(studio.ErrConflict, err))
	}
	evidence, err := a.completionSession(ctx, m)
	if err != nil {
		return c, err
	}
	evidence.Commit, evidence.Tree = preserved.Commit, preserved.Tree
	evidence.Evidence = append(evidence.Evidence, preserved.Reference)
	c.Completion = &evidence
	if stage == flow.DevelopmentFix {
		var assignment flow.FixAssignment
		if err = developmentInput(material, "assignment", &assignment); err != nil {
			return c, err
		}
		if assignment.Review != nil {
			c.FindingsResolved = &flow.FindingsResolution{SourceReview: assignment.Lineage.SourceRun}
			for _, disposition := range result.Output.Dispositions {
				c.FindingsResolved.Dispositions = append(c.FindingsResolved.Dispositions, flow.FindingDisposition{Finding: disposition.Finding, Status: disposition.Status, Evidence: disposition.Evidence})
			}
		}
	}
	return completeDevelopmentSubmission(c, q, stage, submission, material)
}
