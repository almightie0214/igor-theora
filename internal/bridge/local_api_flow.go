package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Resource declarations are deliberately absent: this API does not expose an
// executor or accept client filesystem paths as trusted admission resources.
type localScopePreview struct {
	Project   flow.ProjectKey
	Selection flow.ExecutionScopeSelection
}

type localScopeApproval struct {
	Project               flow.ProjectKey
	CommandID             string
	Selection             flow.ExecutionScopeSelection
	ExpectedScopeRevision uint64
	ExpectedGraphs        []flow.ScopeGraphRevision
	PreviewDigest         [32]byte
}

func (h *LocalAPI) flowRoutes(owner flow.Root) {
	h.authoringRoutes(owner)
	h.routes["/api/flow/publish"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.PublishCommand) (any, error) {
		return owner.Publish(ctx, c)
	})}
	h.routes["/api/flow/scope/preview"] = localRoute{execute: localCommand(func(ctx context.Context, c localScopePreview) (any, error) {
		return owner.PreviewExecutionScope(ctx, flow.ScopePreviewRequest{Project: c.Project, Selection: c.Selection})
	})}
	h.routes["/api/flow/scope/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localScopeApproval) (any, error) {
		return owner.ApproveExecutionScope(ctx, flow.ApproveExecutionScopeCommand{Project: c.Project, CommandID: c.CommandID, Selection: c.Selection, ExpectedScopeRevision: c.ExpectedScopeRevision, ExpectedGraphs: c.ExpectedGraphs, PreviewDigest: c.PreviewDigest})
	})}
	h.routes["/api/flow/policy"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.UpdateExecutionPolicyCommand) (any, error) {
		return owner.UpdateExecutionPolicy(ctx, h.flowCaller(), c)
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
	h.routes["/api/flow/policy/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryExecutionPolicy(ctx, h.flowCaller(), c.Project, c.Revision)
	})}
	h.routes["/api/flow/control/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.QueryExecutionControl(ctx, h.flowCaller(), c.Project)
	})}
}
