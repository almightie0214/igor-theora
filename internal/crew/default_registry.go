package crew

import "slices"

// DefaultRegistry supplies the current developer-loop roles and least authority
// needed to configure a new Project. Provider routes remain operator-selected.
func DefaultRegistry() Registry {
	roles := DefaultRoles()
	registry := Registry{Roles: roles, Agents: make([]Agent, 0, len(roles))}
	for _, role := range roles {
		tools := defaultRoleTools(role.ID)
		registry.Agents = append(registry.Agents, Agent{ID: AgentID(role.ID), Role: role.ID, Tools: ToolPolicy{
			ToolCatalog: slices.Clone(tools), Authority: ToolAuthority{Agent: slices.Clone(tools)},
			Scopes: ToolScopes{Project: slices.Clone(tools), RoomVisibility: slices.Clone(tools), Origin: slices.Clone(tools), ActiveCapabilities: slices.Clone(tools)},
		}})
	}
	return canonicalRegistry(registry)
}

func defaultRoleTools(role RoleID) []ToolID {
	switch role {
	case RoleImplementer, RoleFixer:
		return []ToolID{"workspace.read", "source.read", "workspace.write", "workspace.patch", "process.run"}
	case RoleReviewer:
		return []ToolID{"context.search", "source.read", "workspace.read", "workspace.diff"}
	case RoleConductor:
		return []ToolID{"source.read", "workspace.read"}
	default:
		return nil
	}
}
