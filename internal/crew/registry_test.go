package crew

import (
	"reflect"
	"testing"
)

func registryFixture() Registry {
	return Registry{
		Roles:  DefaultRoles(),
		Agents: []Agent{{ID: "general-reviewer", Role: RoleReviewer}},
		Profiles: []AgentProfile{
			{ID: "general", Agent: "general-reviewer", Role: RoleReviewer, Output: OutputReview, RequiredCapabilities: []Capability{"structured_output"}, Tendency: TendencyDeep},
			{ID: "security", Agent: "general-reviewer", Role: RoleReviewer, Output: OutputReview, RequiredCapabilities: []Capability{"tool_call"}, Tendency: TendencyDeep},
		},
	}
}

func TestRegistryAllowsMultipleProfiles(t *testing.T) {
	r := registryFixture()
	before := registryFixture()
	if err := ValidateRegistry(r); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, before) {
		t.Fatal("validation mutated input")
	}
	r.Agents = append(r.Agents, Agent{ID: "architecture-reviewer", Role: RoleReviewer})
	r.Profiles[1].Agent = "architecture-reviewer"
	if err := ValidateRegistry(r); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryRejectsInvalidIdentityAndReferences(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Registry)
	}{
		{"duplicate role", func(r *Registry) { r.Roles = append(r.Roles, r.Roles[0]) }},
		{"duplicate agent", func(r *Registry) { r.Agents = append(r.Agents, r.Agents[0]) }},
		{"duplicate profile", func(r *Registry) { r.Profiles = append(r.Profiles, r.Profiles[0]) }},
		{"empty role", func(r *Registry) { r.Roles[0].ID = "" }},
		{"whitespace agent", func(r *Registry) { r.Agents[0].ID = " general-reviewer" }},
		{"empty profile", func(r *Registry) { r.Profiles[0].ID = "" }},
		{"agent role missing", func(r *Registry) { r.Agents[0].Role = "missing" }},
		{"profile role missing", func(r *Registry) { r.Profiles[0].Role = "missing" }},
		{"profile agent missing", func(r *Registry) { r.Profiles[0].Agent = "missing" }},
		{"role mismatch", func(r *Registry) { r.Profiles[0].Role = RoleFixer }},
		{"output mismatch", func(r *Registry) { r.Profiles[0].Output = OutputImplementation }},
		{"unknown output", func(r *Registry) { r.Roles[0].Output = "unknown" }},
		{"unknown tendency", func(r *Registry) { r.Profiles[0].Tendency = "fast" }},
		{"empty role tendency", func(r *Registry) { r.Roles[0].Tendency = "" }},
		{"empty capability", func(r *Registry) { r.Profiles[0].RequiredCapabilities = []Capability{""} }},
		{"duplicate capability", func(r *Registry) { r.Roles[0].RequiredCapabilities = []Capability{"tool_call", "tool_call"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := registryFixture()
			tc.mutate(&r)
			if err := ValidateRegistry(r); err == nil {
				t.Fatal("accepted invalid registry")
			}
		})
	}
}

func TestDefaultRoleContracts(t *testing.T) {
	roles := DefaultRoles()
	if len(roles) != 5 {
		t.Fatalf("roles: %v", roles)
	}
	outputs := []OutputContract{OutputImplementation, OutputReview, OutputRevisedArtifact, OutputRepairProposal, OutputTokenAssessment}
	tendencies := []ExecutionTendency{TendencyContinuous, TendencyDeep, TendencyContinuous, TendencyDeep, TendencyDeep}
	for i, role := range roles {
		if role.Output != outputs[i] || role.Tendency != tendencies[i] {
			t.Fatalf("contract: %+v", role)
		}
		expected := []Capability{"tool_call", "structured_output"}
		if role.ID == RoleBudgetConductor {
			expected = []Capability{"structured_output"}
		}
		if !reflect.DeepEqual(role.RequiredCapabilities, expected) {
			t.Fatalf("capabilities: %+v", role)
		}
	}
	roles[0].RequiredCapabilities[0] = "changed"
	if DefaultRoles()[0].RequiredCapabilities[0] != "tool_call" {
		t.Fatal("shared mutable defaults")
	}
}

func TestTendenciesRemainPolicyInputs(t *testing.T) {
	for _, tendency := range []ExecutionTendency{TendencyInteractive, TendencyDeep, TendencyContinuous, TendencyBounded} {
		r := registryFixture()
		r.Profiles[0].Tendency = tendency
		if err := ValidateRegistry(r); err != nil {
			t.Fatal(err)
		}
		if r.Profiles[0].Tendency != tendency {
			t.Fatal("rewrote tendency")
		}
	}
}
