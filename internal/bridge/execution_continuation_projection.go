package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func collectContinuationReceipts(ctx context.Context, rt *bridgeRuntime, list flow.TaskListProjection) map[string]flow.ContinuationReceipt {
	graphs := make([]flow.ScopeGraphRevision, 0, len(list.Goals))
	for _, goal := range list.Goals {
		graphs = append(graphs, flow.ScopeGraphRevision{Goal: goal.Bundle.ID, Graph: goal.Bundle.Graph})
	}
	session := developmentSession{rt: rt}
	stopped, err := session.continuationStartStops(ctx, flow.StartExecutionCommand{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: list.Project}, ExpectedGraphs: graphs})
	if err != nil || len(stopped) == 0 {
		return nil
	}
	configuration, err := rt.root.crew.QueryCurrent(ctx, crew.ProjectKey(list.Project))
	if err != nil {
		return nil
	}
	receipts, err := session.validateContinuationReceipts(ctx, list.Project, stopped, configuration)
	if err != nil {
		return nil
	}
	return receipts
}
