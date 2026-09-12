package crew

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// ResolveRequest names exact configuration, never latest. Tools is an explicit
// requested subset of the persisted effective ceiling; empty means deny-all.
// Studio authenticates the caller's Project and origin before using this API.
type ResolveRequest struct {
	Project      ProjectKey
	Revision     uint64
	ConfigDigest Digest
	Agent        AgentID
	Tools        []ToolID
}

// SnapshotMaterial is detached admission material, not execution evidence.
// ConfigRevision/ConfigDigest pin the selected Role, its Skills and Agent policy.
type SnapshotMaterial struct {
	Project         ProjectKey
	ConfigRevision  uint64
	ConfigDigest    Digest
	Role            Role
	Agent           Agent
	Contract        RoleContract
	AuthorityDigest Digest
	Tools           []ToolID
	Route           RoleRoutePreference
}

// CrewSnapshot retains canonical JSON privately so neither inputs nor returned
// slices can mutate its identity. The zero value carries no usable admission.
type CrewSnapshot struct {
	content string
	digest  Digest
}

func (s CrewSnapshot) Digest() Digest { return s.digest }

func (s CrewSnapshot) Material() SnapshotMaterial {
	var m SnapshotMaterial
	if s.content != "" {
		_ = json.Unmarshal([]byte(s.content), &m)
	}
	return m
}

func (s CrewSnapshot) EffectiveTools() EffectiveToolSet {
	return EffectiveToolSet{tools: s.Material().Tools}
}

// Resolve reads only validated stored bytes. It never reloads repository files,
// accepts caller grants, invokes providers, or substitutes a missing contract/route.
func (s *Store) Resolve(ctx context.Context, req ResolveRequest) (CrewSnapshot, error) {
	r, err := s.Query(ctx, req.Project, req.Revision)
	if err != nil {
		return CrewSnapshot{}, err
	}
	if r.Digest != req.ConfigDigest {
		return CrewSnapshot{}, fmt.Errorf("Crew resolve configuration digest mismatch")
	}
	m, err := selectSnapshotMaterial(r, req.Agent)
	if err != nil {
		return CrewSnapshot{}, err
	}
	policy := m.Agent.Tools
	ceiling, err := ResolveEffectiveTools(m.Role.ID, policy.ToolCatalog, policy.Authority, policy.Scopes)
	if err != nil {
		return CrewSnapshot{}, err
	}
	for _, id := range req.Tools {
		if !ceiling.Allows(id) {
			return CrewSnapshot{}, fmt.Errorf("Crew requested tool exceeds authority: %q", id)
		}
	}
	m.Tools = canonicalToolIDs(req.Tools)
	authority, err := json.Marshal(struct {
		Catalog   []ToolID
		Authority ToolAuthority
		Scopes    ToolScopes
	}{policy.ToolCatalog, policy.Authority, policy.Scopes})
	if err != nil {
		return CrewSnapshot{}, err
	}
	m.AuthorityDigest = sha256.Sum256(authority)
	content, err := json.Marshal(m)
	if err != nil {
		return CrewSnapshot{}, err
	}
	return CrewSnapshot{content: string(content), digest: sha256.Sum256(content)}, nil
}

func selectSnapshotMaterial(r ConfigRevision, agent AgentID) (SnapshotMaterial, error) {
	m := SnapshotMaterial{Project: r.Project, ConfigRevision: r.Revision, ConfigDigest: r.Digest}
	for _, a := range r.Registry.Agents {
		if a.ID == agent {
			m.Agent = a
		}
	}
	if m.Agent.ID == "" {
		return SnapshotMaterial{}, fmt.Errorf("Crew missing agent %q", agent)
	}
	for _, role := range r.Registry.Roles {
		if role.ID == m.Agent.Role {
			m.Role = role
		}
	}
	for _, c := range r.Contracts {
		if c.Role == m.Role.ID {
			m.Contract = c
		}
	}
	for _, route := range r.Routes {
		if route.Role == m.Role.ID {
			m.Route = route
		}
	}
	if m.Role.ID == "" || m.Contract.Role == "" || m.Route.Role == "" {
		return SnapshotMaterial{}, fmt.Errorf("Crew incomplete agent material %q", agent)
	}
	return m, nil
}

// SelectRoleAgent chooses the first identity in canonical order for a new work
// assignment. Existing work uses its recorded Agent, never a fresh selection.
// It does not allocate staff, dispatch work or alter any lifecycle.
func SelectRoleAgent(r Registry, role RoleID) (Agent, error) {
	if err := ValidateRegistry(r); err != nil {
		return Agent{}, err
	}
	var selected Agent
	for _, a := range r.Agents {
		if a.Role == role && (selected.ID == "" || a.ID < selected.ID) {
			selected = a
		}
	}
	if selected.ID == "" {
		return Agent{}, fmt.Errorf("Crew role %q has no Agent", role)
	}
	return selected, nil
}
