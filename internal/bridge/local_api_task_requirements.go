package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localRequirementsPreview struct {
	Project  flow.ProjectKey
	Goal     flow.GoalID
	Task     flow.TaskID
	Proposed string
}
type localRequirementsApproval struct {
	Project   flow.ProjectKey
	CommandID string
	Preview   flow.TaskRequirementsPreview
}
type localRequirementsApply struct {
	Project   flow.ProjectKey
	Goal      flow.GoalID
	Task      flow.TaskID
	CommandID string
}

func (h *LocalAPI) taskRequirementsRoutes(rt *bridgeRuntime) {
	h.routes["/api/task/requirements/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localTaskQuery) (any, error) {
		return rt.root.flow.QueryTaskRequirements(ctx, q.Project, q.Goal, q.Task)
	})}
	h.routes["/api/task/requirements/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c localRequirementsPreview) (any, error) {
		return rt.root.flow.PreviewTaskRequirements(ctx, h.flowCaller(), c.Project, c.Goal, c.Task, c.Proposed)
	})}
	h.routes["/api/task/requirements/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localRequirementsApproval) (any, error) {
		if c.Project != c.Preview.Project {
			return nil, errLocalJSON
		}
		return rt.root.flow.ApproveTaskRequirements(ctx, h.flowCaller(), flow.TaskRequirementsCommand{CommandID: c.CommandID, Preview: c.Preview})
	})}
	h.routes["/api/task/requirements/apply"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localRequirementsApply) (any, error) {
		// Resolve the command within this exact Task before owner mutation.
		q, err := rt.root.flow.QueryTaskRequirements(ctx, c.Project, c.Goal, c.Task)
		if err != nil {
			return nil, err
		}
		found := false
		for _, receipt := range q.Amendments {
			if receipt.CommandID == c.CommandID {
				found = true
			}
		}
		if !found {
			return nil, flow.ErrNotFound
		}
		return rt.root.flow.ApplyTaskRequirements(ctx, h.flowCaller(), c.Project, c.CommandID, func(sources []flow.WorkRecoveryBinding, commit func([]flow.WorkRecoveryBinding) error) error {
			bindings := make([]studio.WorkRecoveryBinding, len(sources))
			for i, source := range sources {
				bindings[i] = studioRecoveryBinding(source)
			}
			err := rt.agents.store.WithTaskRequirementsBoundary(ctx, bindings, func(groups []studio.WorkRecoveryBinding) error {
				return commit(flowRequirementsBindings(groups))
			})
			if errors.Is(err, studio.ErrConflict) {
				return flow.ErrRequirementsPending
			}
			return err
		})
	})}
}

func flowRequirementsBindings(groups []studio.WorkRecoveryBinding) []flow.WorkRecoveryBinding {
	out := make([]flow.WorkRecoveryBinding, len(groups))
	for i, group := range groups {
		out[i] = flow.WorkRecoveryBinding{Project: group.Project, Goal: group.Goal, Task: group.Task, SourceWork: group.SourceWorkUnit, SourceRun: group.SourceRun, DecisionID: group.DecisionID}
		for _, source := range group.Sources {
			out[i].Sources = append(out[i].Sources, flow.WorkRecoverySource{WorkUnit: source.WorkUnit, Runs: append([]string(nil), source.Runs...)})
		}
	}
	return out
}
