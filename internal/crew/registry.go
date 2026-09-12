package crew

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type RoleID string
type AgentID string
type ProfileID string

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

// ExecutionTendency is a policy input, not a numeric budget. Even bounded does
// not synthesize a step cap; explicit budget provenance belongs to admission.
type ExecutionTendency string

const (
	TendencyInteractive ExecutionTendency = "interactive"
	TendencyDeep        ExecutionTendency = "deep"
	TendencyContinuous  ExecutionTendency = "continuous"
	TendencyBounded     ExecutionTendency = "bounded"
)

type Role struct {
	ID                   RoleID
	Output               OutputContract
	RequiredCapabilities []Capability
	Tendency             ExecutionTendency
}

type Agent struct {
	ID   AgentID
	Role RoleID
}

// AgentProfile is persistent configuration, not an execution lifecycle object.
// RequiredCapabilities add to the Role requirements; they cannot replace them.
// Output must match the Role contract. Tendency is an explicit profile preference.
type AgentProfile struct {
	ID                   ProfileID
	Agent                AgentID
	Role                 RoleID
	Output               OutputContract
	RequiredCapabilities []Capability
	Tendency             ExecutionTendency
}

// Registry is caller-owned configuration. Identity is unique per entity kind.
// Validation performs no I/O, normalization, dispatch, or runtime budget resolution.
type Registry struct {
	Roles    []Role
	Agents   []Agent
	Profiles []AgentProfile
}

// DefaultRoles returns independent values for the bootstrap developer loop.
// Reviewer submits findings/verdict, never a source modification. Tool and OS
// enforcement are separate boundaries, not guarantees of this metadata.
func DefaultRoles() []Role {
	return []Role{
		{RoleImplementer, OutputImplementation, []Capability{"tool_call", "structured_output"}, TendencyContinuous},
		{RoleReviewer, OutputReview, []Capability{"tool_call", "structured_output"}, TendencyDeep},
		{RoleFixer, OutputRevisedArtifact, []Capability{"tool_call", "structured_output"}, TendencyContinuous},
		{RoleConductor, OutputRepairProposal, []Capability{"tool_call", "structured_output"}, TendencyDeep},
		{RoleBudgetConductor, OutputTokenAssessment, []Capability{"structured_output"}, TendencyDeep},
	}
}

// ValidateRegistry rejects the first invalid identity, contract, or reference in
// input order. Multiple Agents and Profiles may share a Role; empty registries
// are valid. No defaults are inserted and no caller-owned values are modified.
func ValidateRegistry(r Registry) error {
	roles := make(map[RoleID]Role, len(r.Roles))
	for _, role := range r.Roles {
		if err := addIdentity(roles, role.ID, role, "role"); err != nil {
			return err
		}
		if err := validateContract(role.Output, role.Tendency, role.RequiredCapabilities); err != nil {
			return fmt.Errorf("role %q: %w", role.ID, err)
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
	}
	profiles := make(map[ProfileID]AgentProfile, len(r.Profiles))
	for _, profile := range r.Profiles {
		if err := addIdentity(profiles, profile.ID, profile, "profile"); err != nil {
			return err
		}
		if err := validateProfile(profile, roles, agents); err != nil {
			return fmt.Errorf("profile %q: %w", profile.ID, err)
		}
	}
	return nil
}

func validateProfile(p AgentProfile, roles map[RoleID]Role, agents map[AgentID]Agent) error {
	role, ok := roles[p.Role]
	if !ok {
		return fmt.Errorf("unknown role %q", p.Role)
	}
	agent, ok := agents[p.Agent]
	if !ok {
		return fmt.Errorf("unknown agent %q", p.Agent)
	}
	if agent.Role != p.Role {
		return fmt.Errorf("role %q does not match agent role %q", p.Role, agent.Role)
	}
	if p.Output != role.Output {
		return fmt.Errorf("output %q does not match role output %q", p.Output, role.Output)
	}
	return validateContract(p.Output, p.Tendency, p.RequiredCapabilities)
}

func validateContract(output OutputContract, tendency ExecutionTendency, capabilities []Capability) error {
	switch output {
	case OutputImplementation, OutputReview, OutputRevisedArtifact, OutputRepairProposal, OutputTokenAssessment:
	default:
		return fmt.Errorf("unknown output contract %q", output)
	}
	switch tendency {
	case TendencyInteractive, TendencyDeep, TendencyContinuous, TendencyBounded:
	default:
		return fmt.Errorf("unknown execution tendency %q", tendency)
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
