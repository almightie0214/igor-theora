package crew

import (
	"reflect"
	"testing"
)

func registryFixture() Registry {
	return Registry{
		Roles:  DefaultRoles(),
		Agents: []Agent{{ID: "general-reviewer", Role: RoleReviewer}},
	}
}

func TestRegistryAllowsMultipleAgents(t *testing.T) {
	r := registryFixture()
	before := registryFixture()
	if err := ValidateRegistry(r); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, before) {
		t.Fatal("validation mutated input")
	}
	r.Agents = append(r.Agents, Agent{ID: "architecture-reviewer", Role: RoleReviewer})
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
		{"empty role", func(r *Registry) { r.Roles[0].ID = "" }},
		{"whitespace agent", func(r *Registry) { r.Agents[0].ID = " general-reviewer" }},
		{"agent role missing", func(r *Registry) { r.Agents[0].Role = "missing" }},
		{"empty capability", func(r *Registry) { r.Roles[0].RequiredCapabilities = []Capability{""} }},
		{"unknown output", func(r *Registry) { r.Roles[0].Output = "unknown" }},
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
	for i, role := range roles {
		if role.Output != outputs[i] {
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
