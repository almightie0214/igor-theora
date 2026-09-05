package crew

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"slices"
)

const ConfigSchemaVersion = 1

type ProjectKey string
type CommandID string
type Digest [sha256.Size]byte

var (
	ErrUnsupportedSchema = errors.New("unsupported Crew schema")
	ErrCommandConflict   = errors.New("Crew command payload conflict")
	ErrRevisionConflict  = errors.New("Crew revision conflict")
)

// PublishCommand replaces Project configuration by appending a revision.
// ExpectedRevision is zero for a new Project. Command identity is Project-scoped.
type PublishCommand struct {
	Project          ProjectKey
	Command          CommandID
	ExpectedRevision uint64
	SchemaVersion    int
	Registry         Registry
	Contracts        []RoleContract        `json:",omitempty"`
	Routes           []RoleRoutePreference `json:",omitempty"`
	Materials        []ProfileMaterial     `json:",omitempty"`
}

// ConfigRevision is a detached value: modifying it never updates persisted state.
type ConfigRevision struct {
	Project       ProjectKey
	Revision      uint64
	SchemaVersion int
	Digest        Digest
	Registry      Registry
	Contracts     []RoleContract
	Routes        []RoleRoutePreference
	Materials     []ProfileMaterial
}

func canonicalRegistry(r Registry) Registry {
	r.Roles = append([]Role{}, r.Roles...)
	r.Agents = append([]Agent{}, r.Agents...)
	r.Profiles = append([]AgentProfile{}, r.Profiles...)
	for i := range r.Roles {
		r.Roles[i].RequiredCapabilities = canonicalCapabilities(r.Roles[i].RequiredCapabilities)
	}
	for i := range r.Profiles {
		r.Profiles[i].RequiredCapabilities = canonicalCapabilities(r.Profiles[i].RequiredCapabilities)
	}
	slices.SortFunc(r.Roles, func(a, b Role) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(r.Agents, func(a, b Agent) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(r.Profiles, func(a, b AgentProfile) int { return cmp.Compare(a.ID, b.ID) })
	return r
}

func canonicalCapabilities(c []Capability) []Capability {
	c = append([]Capability{}, c...)
	slices.Sort(c)
	return c
}

func preparePublish(c PublishCommand) ([]byte, Digest, Digest, error) {
	if c.SchemaVersion != ConfigSchemaVersion {
		return nil, Digest{}, Digest{}, ErrUnsupportedSchema
	}
	if c.ExpectedRevision >= math.MaxInt64 {
		return nil, Digest{}, Digest{}, ErrRevisionConflict
	}
	if err := addIdentity(map[ProjectKey]struct{}{}, c.Project, struct{}{}, "project"); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	if err := addIdentity(map[CommandID]struct{}{}, c.Command, struct{}{}, "command"); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	if err := ValidateRegistry(c.Registry); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	if err := validateContracts(c.Contracts, c.Registry); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	c.Contracts = append([]RoleContract(nil), c.Contracts...)
	slices.SortFunc(c.Contracts, func(a, b RoleContract) int { return cmp.Compare(a.Role, b.Role) })
	if err := ValidateRoutePreferences(c.Routes, c.Registry); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	c.Routes = canonicalRoutes(c.Routes)
	if err := validateMaterials(c.Materials, c.Registry); err != nil {
		return nil, Digest{}, Digest{}, err
	}
	c.Materials = canonicalMaterials(c.Materials)
	c.Registry = canonicalRegistry(c.Registry)
	// Version and Project bind content identity; command/revision are not content.
	content, err := json.Marshal(struct {
		Project       ProjectKey
		SchemaVersion int
		Registry      Registry
		Contracts     []RoleContract        `json:",omitempty"`
		Routes        []RoleRoutePreference `json:",omitempty"`
		Materials     []ProfileMaterial     `json:",omitempty"`
	}{c.Project, c.SchemaVersion, c.Registry, c.Contracts, c.Routes, c.Materials})
	if err != nil {
		return nil, Digest{}, Digest{}, err
	}
	payload, err := json.Marshal(c)
	return content, sha256.Sum256(content), sha256.Sum256(payload), err
}
