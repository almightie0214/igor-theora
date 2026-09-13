package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) currentRepairActions(ctx context.Context, m studio.RunManifest, allowed []flow.ConflictRepairAction) ([]flow.ConflictRepairAction, error) {
	request, err := s.runtime.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return nil, err
	}
	original, err := s.runtime.root.crew.Resolve(ctx, request)
	if err != nil {
		return nil, err
	}
	role := original.Material().Role.ID
	if role != crew.RoleImplementer && role != crew.RoleFixer {
		return nil, errRepairCrewUnavailable
	}
	current, err := s.runtime.root.crew.QueryCurrent(ctx, request.Project)
	if err != nil {
		return nil, err
	}
	out := []flow.ConflictRepairAction{}
	for _, action := range allowed {
		permitted, err := repairActionAuthority(current.Registry, original.Material(), action)
		if err != nil {
			return nil, err
		}
		if permitted {
			out = append(out, action)
		}
	}
	return out, nil
}

func repairActionAuthority(registry crew.Registry, original crew.SnapshotMaterial, action flow.ConflictRepairAction) (bool, error) {
	if action == flow.ConflictReprepare {
		return true, nil
	}
	if action == flow.ConflictIsolatedFixer {
		return repairIsolatedAuthority(registry)
	}
	if action != flow.ConflictOriginalImplementer {
		return false, nil
	}
	for _, agent := range registry.Agents {
		if action == flow.ConflictOriginalImplementer && (agent.ID != original.Agent.ID || agent.Role != original.Role.ID) {
			continue
		}
		policy := agent.Tools
		ceiling, err := crew.ResolveEffectiveTools(agent.Role, policy.ToolCatalog, policy.Authority, policy.Scopes)
		if err != nil {
			return false, err
		}
		if action == flow.ConflictOriginalImplementer {
			return repairToolsCovered(ceiling, original.Tools), nil
		}
	}
	return false, nil
}

func repairIsolatedAuthority(registry crew.Registry) (bool, error) {
	if err := crew.ValidateRegistry(registry); err != nil {
		return false, err
	}
	agent, err := crew.SelectRoleAgent(registry, crew.RoleFixer)
	if err != nil {
		return false, nil
	}
	p := agent.Tools
	ceiling, err := crew.ResolveEffectiveTools(agent.Role, p.ToolCatalog, p.Authority, p.Scopes)
	if err != nil {
		return false, err
	}
	return ceiling.Allows("workspace.write") || ceiling.Allows("workspace.patch"), nil
}

func repairToolsCovered(ceiling crew.EffectiveToolSet, requested []crew.ToolID) bool {
	if !ceiling.Allows("workspace.write") && !ceiling.Allows("workspace.patch") {
		return false
	}
	for _, tool := range requested {
		if !ceiling.Allows(tool) {
			return false
		}
	}
	return true
}
