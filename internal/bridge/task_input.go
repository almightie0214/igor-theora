package bridge

import (
	"context"
	"strconv"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type taskInputRecipient struct {
	Target    string
	Name      string
	Run       studio.AgentRunID
	Execution string
}

// Candidates come from Flow's current claims and Studio's exact execution
// mapping. A representative Run or worker name is never routing authority.
func taskInputRecipients(ctx context.Context, store *studio.Store, boundary flow.TaskInputBoundary) ([]taskInputRecipient, error) {
	ids := make([]string, len(boundary.Candidates))
	for i, candidate := range boundary.Candidates {
		ids[i] = candidate.RunID
	}
	if len(ids) == 0 {
		return []taskInputRecipient{}, nil
	}
	runs, err := store.QueryExecutionRunOwners(ctx, string(boundary.Project), ids)
	if err != nil {
		return nil, err
	}
	out := []taskInputRecipient{}
	for _, candidate := range boundary.Candidates {
		for _, run := range runs {
			if run.Execution != candidate.RunID || run.Goal != string(boundary.Goal) || run.Task != string(boundary.Task) || run.WorkUnit != string(candidate.WorkUnit) || run.Lane.Room.Project != string(boundary.Project) {
				continue
			}
			if run.Loop == nil || run.Loop.State != "executing" {
				continue
			}
			out = append(out, taskInputRecipient{Target: run.WorkUnit, Name: candidate.Name, Run: run.ID, Execution: run.Execution})
		}
	}
	return out, nil
}

func taskInputGuard(root Root) func(context.Context, studio.CallExecutionClaim, func(studio.TaskInputBoundary) error) error {
	return func(ctx context.Context, claim studio.CallExecutionClaim, apply func(studio.TaskInputBoundary) error) error {
		return root.flow.WithTaskInputBoundary(ctx, flow.ExecutionClaim{Project: flow.ProjectKey(claim.Project), RunID: claim.RunID, Epoch: claim.Epoch, ClaimToken: claim.ClaimToken}, func(boundary flow.TaskInputBoundary) error {
			recipients, err := taskInputRecipients(ctx, root.studio, boundary)
			if err != nil {
				return err
			}
			b := studio.TaskInputBoundary{Project: string(boundary.Project), Goal: string(boundary.Goal), Task: string(boundary.Task), RequirementsRevision: strconv.FormatUint(boundary.RequirementsRevision, 10), Requirements: boundary.Effective}
			matches := 0
			for _, recipient := range recipients {
				if recipient.Execution == claim.RunID {
					matches++
					b.Target = recipient.Target
				}
			}
			b.Eligible = matches == 1
			b.AllowUntargeted = b.Eligible && len(recipients) == 1
			return apply(b)
		})
	}
}
