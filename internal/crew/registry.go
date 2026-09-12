package crew

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type RoleID string
type AgentID string

const (
	RoleImplementer     RoleID = "implementer"
	RoleReviewer        RoleID = "reviewer"
	RoleFixer           RoleID = "fixer"
	RoleConductor       RoleID = "maestro-conductor"
	RoleBudgetConductor RoleID = "budget-conductor"
)

// OutputContract describes the required submission, not Flow acceptance.
type OutputContract string

const (
	OutputImplementation  OutputContract = "implementation_result"
	OutputReview          OutputContract = "findings_and_verdict"
	OutputRevisedArtifact OutputContract = "revised_artifact"
	OutputRepairProposal  OutputContract = "repair_proposal"
	OutputTokenAssessment OutputContract = "token_assessment"
)

// Capability names describe model requirements, never Tool grants or availability.
// Studio's catalog validates support when resolving an actual route.
type Capability string

type Role struct {
	ID                   RoleID
	Output               OutputContract
	RequiredCapabilities []Capability
	Skills               SkillResolution
}

type Agent struct {
	ID    AgentID
	Role  RoleID
	Tools ToolPolicy
}

// Registry is caller-owned configuration. Identity is unique per entity kind.
// Validation performs no I/O, normalization, dispatch, or runtime budget resolution.
type Registry struct {
	Roles  []Role
	Agents []Agent
}

// DefaultRoles returns independent values for the bootstrap developer loop.
// Reviewer submits findings/verdict, never a source modification. Tool and OS
// enforcement are separate boundaries, not guarantees of this metadata.
func DefaultRoles() []Role {
	return []Role{
		{ID: RoleImplementer, Output: OutputImplementation, RequiredCapabilities: []Capability{"tool_call", "structured_output"}},
		{ID: RoleReviewer, Output: OutputReview, RequiredCapabilities: []Capability{"tool_call", "structured_output"}},
		{ID: RoleFixer, Output: OutputRevisedArtifact, RequiredCapabilities: []Capability{"tool_call", "structured_output"}},
		{ID: RoleConductor, Output: OutputRepairProposal, RequiredCapabilities: []Capability{"tool_call", "structured_output"}},
		{ID: RoleBudgetConductor, Output: OutputTokenAssessment, RequiredCapabilities: []Capability{"structured_output"}},
	}
}

// ValidateRegistry rejects the first invalid identity, contract, or reference in
// input order. Multiple Agents may share a Role and its Skills; empty registries
// are valid. No defaults are inserted and no caller-owned values are modified.
func ValidateRegistry(r Registry) error {
	roles := make(map[RoleID]Role, len(r.Roles))
	for _, role := range r.Roles {
		if err := addIdentity(roles, role.ID, role, "role"); err != nil {
			return err
		}
		if err := validateContract(role.Output, role.RequiredCapabilities); err != nil {
			return fmt.Errorf("role %q: %w", role.ID, err)
		}
		if err := validateStoredSkills(role.Skills); err != nil {
			return fmt.Errorf("role %q skills: %w", role.ID, err)
		}
	}
	agents := make(map[AgentID]Agent, len(r.Agents))
	for _, agent := range r.Agents {
		if err := addIdentity(agents, agent.ID, agent, "agent"); err != nil {
			return err
		}
		if _, ok := roles[agent.Role]; !ok {
			return fmt.Errorf("agent %q: unknown role %q", agent.ID, agent.Role)
		}
		p := agent.Tools
		if _, err := ResolveEffectiveTools(agent.Role, p.ToolCatalog, p.Authority, p.Scopes); err != nil {
			return fmt.Errorf("agent %q tools: %w", agent.ID, err)
		}
	}
	return nil
}

func validateContract(output OutputContract, capabilities []Capability) error {
	switch output {
	case OutputImplementation, OutputReview, OutputRevisedArtifact, OutputRepairProposal, OutputTokenAssessment:
	default:
		return fmt.Errorf("unknown output contract %q", output)
	}
	seen := make(map[Capability]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if err := addIdentity(seen, capability, struct{}{}, "capability"); err != nil {
			return err
		}
	}
	return nil
}

func addIdentity[K ~string, V any](seen map[K]V, id K, value V, kind string) error {
	// JSON replaces invalid UTF-8; reject it before identity or receipt hashing.
	if !utf8.ValidString(string(id)) || id == "" || strings.IndexFunc(string(id), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("invalid %s identity %q", kind, id)
	}
	if _, exists := seen[id]; exists {
		return fmt.Errorf("duplicate %s identity %q", kind, id)
	}
	seen[id] = value
	return nil
}
