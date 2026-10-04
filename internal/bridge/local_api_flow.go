package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type localExecutionStartPreview struct {
	Project flow.ProjectKey
	Kind    flow.ExecutionTargetKind
	Goal    flow.GoalID `json:",omitempty"`
	Task    flow.TaskID `json:",omitempty"`
	Mode    flow.ExecutionStartMode
}

type localExecutionStartCommand struct {
	Checkpoints            []flow.ExecutionStartCheckpoint `json:",omitempty"`
	Project                flow.ProjectKey
	Kind                   flow.ExecutionTargetKind
	Goal                   flow.GoalID `json:",omitempty"`
	Task                   flow.TaskID `json:",omitempty"`
	CommandID              string
	Mode                   flow.ExecutionStartMode
	ExpectedHoldGeneration uint64
	ExpectedScopeRevision  uint64
	ExpectedGraphs         []flow.ScopeGraphRevision
	PreviewDigest          [32]byte
	Reason                 string
}

type localExecutionStopCommand struct {
	Project            flow.ProjectKey
	Kind               flow.ExecutionTargetKind
	Goal               flow.GoalID `json:",omitempty"`
	Task               flow.TaskID `json:",omitempty"`
	CommandID          string
	ExpectedGeneration uint64
	Reason             string
}

func localExecutionTarget(project flow.ProjectKey, kind flow.ExecutionTargetKind, goal flow.GoalID, task flow.TaskID) flow.ExecutionTarget {
	return flow.ExecutionTarget{Kind: kind, Project: project, Goal: goal, Task: task}
}

func (h *LocalAPI) flowRoutes(owner flow.Root) {
	h.authoringRoutes(owner)
	h.routes["/api/flow/publish"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.PublishCommand) (any, error) {
		// An authoring Decision reference is reserved before approval. Only the
		// authoring owner may admit that provenance after checking the Decision.
		if c.Bundle.AuthoringOrigin != nil {
			return nil, flow.ErrIdentityConflict
		}
		return owner.Publish(ctx, c)
	})}
	h.routes["/api/flow/control"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.SetExecutionPausedCommand) (any, error) {
		return owner.SetExecutionPaused(ctx, h.flowCaller(), c)
	})}
	h.flowQueryRoutes(owner)
}

func (h *LocalAPI) flowQueryRoutes(owner flow.Root) {
	h.routes["/api/flow/tasks/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryTaskList(ctx, c.Project)
	})}
	h.routes["/api/flow/bundle/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryBundle(ctx, c.Project, c.Goal, c.Revision)
	})}
	h.routes["/api/flow/runtime/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryRuntime(ctx, c.Project, c.Goal)
	})}
	h.routes["/api/flow/scope/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryExecutionScope(ctx, c.Project)
	})}
	h.routes["/api/flow/scope/progress"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryExecutionScopeProgress(ctx, c.Project)
	})}
	h.routes["/api/flow/control/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryExecutionControl(ctx, h.flowCaller(), c.Project)
	})}
}
