package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type localRotationCommand struct {
	Project          flow.ProjectKey
	Command          string
	Provider         string
	ExpectedRevision uint64
	Mode             studio.RotationMode
}

type localRevocationCommand struct {
	Project         flow.ProjectKey
	Command         string
	ApprovalID      string
	ApprovalCommand string
}

// localSettingsContext exposes only the trusted session identity and ceilings
// needed to compose explicit approvals. It grants no client-configured authority.
type localSettingsContext struct {
	Project           flow.ProjectKey
	Principal         string
	AuthorityRevision string
	Mutations         bool
	CrewCeiling       flow.ExecutionLimits
	ProjectCeiling    flow.ExecutionLimits
	Defaults          flow.ExecutionLimits
}

func (h *LocalAPI) studioRoutes(owner *studio.Store) {
	h.routes["/api/settings/query"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		c := h.config
		return localSettingsContext{c.Project, c.Principal, c.AuthorityRevision, c.Mutations, c.CrewCeiling, c.ProjectCeiling, executionDefaults(c.CrewCeiling, c.ProjectCeiling)}, nil
	})}
	caller := studio.ProcessCaller{Project: string(h.config.Project), Principal: h.config.Principal, PolicyRevision: h.config.AuthorityRevision, Operator: true}
	policy := studio.PolicyCaller{Principal: h.config.Principal, Administrator: h.config.Administrator}
	h.routes["/api/studio/profiles/query"] = localRoute{execute: localCommand(func(_ context.Context, _ localQuery) (any, error) {
		return studio.ProcessProfiles(), nil
	})}
	h.routes["/api/studio/profile/approve"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c studio.ApprovalCommand) (any, error) {
		// Approver/policy in the payload are expected identity, not caller authority.
		// Studio rejects mismatches instead of silently rewriting a stale approval.
		return owner.ApproveProcess(ctx, caller, c)
	})}
	h.routes["/api/studio/profile/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.ProcessApprovalByCommand(ctx, caller, string(c.Project), c.Command)
	})}
	h.routes["/api/studio/profile/revoke"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c localRevocationCommand) (any, error) {
		prior, err := owner.ProcessApprovalByCommand(ctx, caller, string(c.Project), c.ApprovalCommand)
		if err != nil {
			return nil, err
		}
		if prior.Approval.ID != c.ApprovalID {
			return nil, studio.ErrConflict
		}
		if err := owner.RevokeProcess(ctx, caller, string(c.Project), c.ApprovalID, c.Command); err != nil {
			return nil, err
		}
		// Return durable owner evidence, not an optimistic boolean.
		return owner.ProcessApprovalByCommand(ctx, caller, string(c.Project), c.ApprovalCommand)
	})}
	h.routes["/api/studio/rotation"] = localRoute{mutation: true, admin: true, execute: localCommand(func(ctx context.Context, c localRotationCommand) (any, error) {
		return owner.PublishRotation(ctx, policy, studio.RotationCommand{Command: c.Command, Provider: c.Provider, ExpectedRevision: c.ExpectedRevision, Mode: c.Mode})
	})}
	h.routes["/api/studio/rotation/query"] = localRoute{admin: true, execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.Rotation(ctx, policy, c.Provider, c.Revision)
	})}
}

func (h *LocalAPI) crewRoutes(owner crew.Root, runtime *studio.Store) {
	h.routes["/api/crew/publish"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c crew.PublishCommand) (any, error) {
		return h.publishRoleSettings(ctx, owner, runtime, c)
	})}
	h.routes["/api/crew/query"] = localRoute{execute: localCommand(func(ctx context.Context, c localQuery) (any, error) {
		return owner.Query(ctx, crew.ProjectKey(c.Project), c.Revision)
	})}
}
