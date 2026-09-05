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
	Profile      ProfileID
	Tools        []ToolID
}

// SnapshotMaterial is detached admission material, not execution evidence.
// ConfigRevision/ConfigDigest pin every selected Role, Agent and Profile field.
type SnapshotMaterial struct {
	Project         ProjectKey
	ConfigRevision  uint64
	ConfigDigest    Digest
	Role            Role
	Agent           Agent
	Profile         AgentProfile
	Contract        RoleContract
	Skills          SkillResolution
	ToolPolicy      ProfileMaterial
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
	m, err := selectSnapshotMaterial(r, req.Profile)
	if err != nil {
		return CrewSnapshot{}, err
	}
	policy := m.ToolPolicy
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

func profileIdentities(r Registry, p AgentProfile) (Role, Agent) {
	var role Role
	var agent Agent
	for _, candidate := range r.Roles {
		if candidate.ID == p.Role {
			role = candidate
		}
	}
	for _, candidate := range r.Agents {
		if candidate.ID == p.Agent {
			agent = candidate
		}
	}
	return role, agent
}

func selectSnapshotMaterial(r ConfigRevision, profile ProfileID) (SnapshotMaterial, error) {
	m := SnapshotMaterial{Project: r.Project, ConfigRevision: r.Revision, ConfigDigest: r.Digest}
	for _, p := range r.Registry.Profiles {
		if p.ID == profile {
			m.Profile = p
		}
	}
	if m.Profile.ID == "" {
		return SnapshotMaterial{}, fmt.Errorf("Crew missing profile %q", profile)
	}
	m.Role, m.Agent = profileIdentities(r.Registry, m.Profile)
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
	for _, policy := range canonicalMaterials(r.Materials) {
		if policy.Profile == profile {
			m.ToolPolicy = policy
			m.Skills = policy.Skills
		}
	}
	if m.Contract.Role == "" || m.Route.Role == "" || m.ToolPolicy.Profile == "" {
		return SnapshotMaterial{}, fmt.Errorf("Crew incomplete profile material %q", profile)
	}
	return m, nil
}
