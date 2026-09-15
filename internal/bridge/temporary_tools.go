package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localToolDelegation struct {
	Project      flow.ProjectKey
	Run, Command string
	Tool         crew.ToolID
	Reason       string
	ExpiresAt    time.Time
}

type localToolRequest struct {
	Project        flow.ProjectKey
	Run, Command   string
	Tool           crew.ToolID
	Reason, Impact string
}

func (h *LocalAPI) temporaryToolRoutes(rt *bridgeRuntime) {
	h.routes["/api/crew/tools/delegate"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localToolDelegation) (any, error) {
		m, err := rt.agents.store.NodeRunManifest(ctx, string(c.Project), c.Run)
		if err != nil {
			return nil, err
		}
		b, err := temporaryToolBinding(ctx, rt.root, m)
		if err != nil {
			return nil, err
		}
		caller := crew.TemporaryCaller{Project: crew.ProjectKey(c.Project), Principal: h.config.Principal, Authority: h.config.AuthorityRevision, Tools: h.config.TemporaryTools}
		return rt.root.crew.DelegateTool(ctx, caller, crew.DelegateToolCommand{Command: c.Command, Binding: b, Tool: c.Tool, Reason: c.Reason, ExpiresAt: c.ExpiresAt}, func(ctx context.Context) error { return temporaryWorkCurrent(ctx, rt.root, m) })
	})}
	h.routes["/api/crew/tools/request"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localToolRequest) (any, error) {
		m, err := rt.agents.store.NodeRunManifest(ctx, string(c.Project), c.Run)
		if err != nil {
			return nil, err
		}
		return requestTemporaryTool(ctx, rt.root, m, c.Command, string(c.Tool), c.Reason, c.Impact, h.config.TemporaryTools)
	})}
	h.routes["/api/crew/tools/revoke"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c crew.RevokeToolCommand) (any, error) {
		return rt.root.crew.RevokeTool(ctx, c)
	})}
	h.routes["/api/crew/tools/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return rt.root.crew.QueryTemporaryTools(ctx, crew.ProjectKey(c.Project), func(ctx context.Context, b crew.TemporaryBinding) error {
			m, err := rt.agents.store.NodeRunManifest(ctx, string(b.Project), b.AgentRun)
			if err != nil {
				return err
			}
			return temporaryWorkCurrent(ctx, rt.root, m)
		})
	})}

}

// Bind once at server composition, before dispatch starts. Opening a read-only
// API session must not replace a running executor's host authority.
func bindTemporaryToolPort(rt *bridgeRuntime, config LocalAPIConfig) {
	ceiling := slices.Clone(config.TemporaryTools)
	rt.agents.store.BindTemporaryTools(studio.TemporaryToolPort{
		Request: func(ctx context.Context, m studio.RunManifest, id, tool, reason, impact string) (studio.TemporaryToolDecision, error) {
			if m.Admission.Origin.NodeRun == nil || m.Admission.Origin.NodeRun.Project != string(config.Project) {
				return studio.TemporaryToolDecision{}, crew.ErrTemporaryDenied
			}
			if !slices.Contains(ceiling, crew.ToolID(tool)) {
				return studio.TemporaryToolDecision{Tool: tool, Status: "denied", Reason: "current host Tool ceiling excludes the request"}, nil
			}
			return requestTemporaryTool(ctx, rt.root, m, id, tool, reason, impact, ceiling)
		},
		Use: func(ctx context.Context, m studio.RunManifest, grant string, apply func() error) error {
			b, err := temporaryToolBinding(ctx, rt.root, m)
			if err != nil {
				return err
			}
			if string(b.Project) != string(config.Project) {
				return crew.ErrTemporaryDenied
			}
			return rt.root.crew.WithTemporaryTool(ctx, b, grant, func(ctx context.Context) error { return temporaryWorkCurrent(ctx, rt.root, m) }, func(g crew.TemporaryResult) error {
				if !slices.Contains(ceiling, g.Tool) {
					return crew.ErrTemporaryDenied
				}
				return apply()
			})
		},
	})
}

func requestTemporaryTool(ctx context.Context, root Root, m studio.RunManifest, id, tool, reason, impact string, ceiling []crew.ToolID) (out studio.TemporaryToolDecision, err error) {
	b, err := temporaryToolBinding(ctx, root, m)
	if err != nil {
		return out, err
	}
	r, err := root.crew.RequestTool(ctx, crew.RequestToolCommand{Command: id, Binding: b, Tool: crew.ToolID(tool), Reason: reason, Impact: impact}, func(ctx context.Context) error {
		if !slices.Contains(ceiling, crew.ToolID(tool)) {
			return fmt.Errorf("%w: current host Tool ceiling excludes the request", crew.ErrTemporaryDenied)
		}
		return temporaryWorkCurrent(ctx, root, m)
	})
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(r)
	return studio.TemporaryToolDecision{Grant: r.Grant, Tool: string(r.Tool), Status: r.Status, Reason: r.Reason, Evidence: raw}, err
}

func temporaryToolBinding(ctx context.Context, root Root, m studio.RunManifest) (out crew.TemporaryBinding, err error) {
	q := m.Admission.Origin.NodeRun
	if q == nil || q.Material == nil {
		return out, studio.ErrConflict
	}
	if _, err := root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest); err != nil {
		return out, err
	}
	var material crew.SnapshotMaterial
	if err = json.Unmarshal(m.Admission.Crew, &material); err != nil {
		return out, err
	}
	// Full manifest identity includes paths, immutable task material, exact Role,
	// Lane, scope approval and work assignment. Run is deliberately narrower than
	// Task: a new Run requires a new explicit delegation, never inherited grants.
	return crew.TemporaryBinding{Project: material.Project, Goal: q.Goal, Task: q.Task, Work: q.Node, AgentRun: q.RunID, Agent: material.Agent.ID, Role: material.Role.ID, ConfigRevision: material.ConfigRevision, ConfigDigest: material.ConfigDigest, ScopeDigest: crew.Digest(m.Digest), GoalObjective: q.Material.GoalObjective, TaskObjective: q.Material.TaskObjective}, nil
}

func temporaryWorkCurrent(ctx context.Context, root Root, m studio.RunManifest) error {
	n := m.Admission.Origin.NodeRun
	if n == nil {
		return studio.ErrConflict
	}
	r, err := root.flow.QueryRuntime(ctx, flow.ProjectKey(n.Project), flow.GoalID(n.Goal))
	if err != nil {
		return err
	}
	e, ok := r.Nodes[flow.NodeID(n.Node)]
	if !ok || e.LatestRun != n.RunID || (e.RunState != "running" && e.RunState != "waiting") {
		return crew.ErrTemporaryWorkEnded
	}
	bundle, err := root.flow.QueryBundle(ctx, flow.ProjectKey(n.Project), flow.GoalID(n.Goal), 0)
	if err != nil {
		return err
	}
	var original flow.GraphRevision
	if err := json.Unmarshal(n.TaskGraph, &original); err != nil {
		return err
	}
	if bundle.Graph != original {
		return crew.ErrTemporaryWorkEnded
	}
	scope, err := root.flow.QueryExecutionScope(ctx, flow.ProjectKey(n.Project))
	if err != nil {
		return err
	}
	if scope.Revision != n.ScopeRevision {
		return crew.ErrTemporaryWorkEnded
	}
	return nil
}
