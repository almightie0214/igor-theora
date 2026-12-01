package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/agent"
)

func implementGoalEvidence(a *attemptState, spec *agent.Spec) {
	if a.task.GoalReview && a.conversation == nil && a.goalEvidence != "" {
		spec.Packet += a.goalEvidence
	}
}

func reviewGoalEvidence(a *attemptState, spec *agent.Spec) {
	if len(a.goalMerges) > 0 && len(spec.DiffRanges) == 0 {
		spec.DiffRanges = goalMergeRanges(a.goalMerges)
	}
	if spec.Prior == nil {
		spec.Packet += a.goalEvidence
	}
}

func goalFixEvidenceSection(body string) string {
	if body == "" {
		return ""
	}
	return "\n# Goal review evidence\n\n기존 Task의 색인과 고정 검토 자료다.\n" + body
}

func (e *Engine) ensureGoalMerges(ctx context.Context, a *attemptState) ([]goalReviewMerge, error) {
	if len(a.goalMerges) > 0 {
		return a.goalMerges, nil
	}
	merges, err := e.goalReviewMerges(ctx, a.task.GoalID)
	if err != nil {
		return nil, err
	}
	a.goalMerges = merges
	return merges, nil
}

func (e *Engine) goalFixImplementEvidence(ctx context.Context, a *attemptState) error {
	return e.goalFixEvidence(ctx, a, "implementer")
}

func (e *Engine) goalFixReviewEvidence(ctx context.Context, a *attemptState) error {
	return e.goalFixEvidence(ctx, a, "reviewer")
}

func (e *Engine) goalFixEvidence(ctx context.Context, a *attemptState, role string) error {
	merges, err := e.ensureGoalMerges(ctx, a)
	if err != nil {
		return err
	}
	index, err := e.buildGoalReviewIndex(ctx, a.task.GoalID, merges, role)
	if err != nil {
		return err
	}
	a.goalEvidence = goalFixEvidenceSection(index)
	return nil
}
