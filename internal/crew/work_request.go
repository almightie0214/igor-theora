package crew

import "fmt"

// WorkRequest resolves an exact existing employee or selects one for new work
// within a single frozen configuration. It returns the Crew ceiling; Studio
// selects implemented Tools for the actual execution scope.
func WorkRequest(current ConfigRevision, role RoleID, assigned AgentID) (ResolveRequest, error) {
	if assigned == "" {
		a, err := SelectRoleAgent(current.Registry, role)
		if err != nil {
			return ResolveRequest{}, err
		}
		assigned = a.ID
	}
	m, err := selectSnapshotMaterial(current, assigned)
	if err != nil {
		return ResolveRequest{}, err
	}
	if m.Role.ID != role {
		return ResolveRequest{}, fmt.Errorf("Crew employee %q no longer has required Role %q", assigned, role)
	}
	p := m.Agent.Tools
	ceiling, err := ResolveEffectiveTools(role, p.ToolCatalog, p.Authority, p.Scopes)
	if err != nil {
		return ResolveRequest{}, err
	}
	return ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest, Agent: assigned, Tools: ceiling.Tools()}, nil
}
