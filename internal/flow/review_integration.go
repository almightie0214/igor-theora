package flow

import (
	"context"
	"database/sql"
)

func validateReviewIntegrationResult(c SettleCommand, g WorkflowSpecification, binding DevelopmentWorkBinding) error {
	required := g.Development != nil && binding.Stage == DevelopmentReview && c.Class == "success" && c.EffectState == "settled" && c.Outcome == string(DevelopmentReviewPassed)
	if required != (c.ReviewIntegration != nil) {
		return ErrInvalidResult
	}
	return nil
}

// Flow alone chooses the successor in the current source branch/round. External
// candidate/gate/implementation reads have already finished in trusted composition;
// the transaction revalidates their binding against accepted producer evidence.
func settleReviewReadiness(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, next GoalBundle) (*IntegrationReadinessReceipt, error) {
	task := lineageTask(next, q.Task)
	binding, _ := developmentBinding(task.Workflow, q.WorkUnit)
	if err := validateReviewIntegrationResult(c, task.Workflow, binding); err != nil {
		return nil, err
	}
	if c.ReviewIntegration == nil {
		return nil, nil
	}
	node, err := reviewPublishSuccessor(task.Workflow, q.WorkUnit)
	if err != nil {
		return nil, err
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, task, q.Project, q.WorkUnit)
	if err != nil {
		return nil, err
	}
	if !allowed || entry == nil {
		return nil, ErrInvalidResult
	}
	command := ReadyIntegrationCommand{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: node, CommandID: "development-ready-" + q.RunID, ExpectedWorkflowRun: task.Workflow.WorkflowRun, Reservation: entry.Identity, Candidate: *c.ReviewIntegration}
	receipt, err := persistReviewReadiness(ctx, tx, command, q.RunID)
	return &receipt, err
}

func reviewPublishSuccessor(g WorkflowSpecification, review WorkID) (WorkID, error) {
	source, ok := developmentBinding(g, review)
	if !ok || source.Retired || source.Stage != DevelopmentReview {
		return "", ErrInvalidResult
	}
	var selected WorkID
	for _, edge := range g.Requirements {
		if edge.From != review || edge.Kind != Consumes || edge.Input != "review" {
			continue
		}
		node, ok := developmentBinding(g, edge.To)
		if !ok || node.Retired || node.Stage != DevelopmentPublish || node.BranchID != source.BranchID || node.Round != source.Round {
			continue
		}
		if selected != "" {
			return "", ErrInvalidResult
		}
		selected = node.ID
	}
	if selected == "" {
		return "", ErrInvalidResult
	}
	return selected, nil
}
