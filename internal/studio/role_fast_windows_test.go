package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestRoleFastProjectionBindingAndWire(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	a, fast := roleFastChoice(t, s, command.Prepared.ID)
	request := command.Request
	if request.Tier != fast.ID || request.Scope.Model != a.Models[0].ID || request.Effort != "high" {
		t.Fatal("Crew admission/Run composition changed the selected options")
	}
	encoded, err := EncodeCodexInvocation(request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Tier string `json:"service_tier"`
	}
	if json.Unmarshal(encoded.Body, &wire) != nil || wire.Tier != fast.ID {
		t.Fatal("Fast wire ID changed")
	}
}

func roleFastChoice(t *testing.T, s *Store, id AccountID) (RoleAccountChoice, CatalogTier) {
	t.Helper()
	choices, err := s.RoleAccounts(context.Background(), []AccountID{id})
	if err != nil || len(choices.Accounts) != 1 {
		t.Fatalf("choices: %+v %v", choices, err)
	}
	a := choices.Accounts[0]
	m := a.Models[0]
	if a.Provider != "openai" || a.Protocol != CodexProtocol || m.DisplayName != "Observed Model" || len(m.TierOptions) != 1 {
		t.Fatalf("display metadata missing: %+v", a)
	}
	fast := m.TierOptions[0]
	if fast.Name != "Fast" || fast.ID != "priority" {
		t.Fatalf("observed Fast metadata changed: %+v", fast)
	}
	return a, fast
}

func TestRoleFastExactValidationPreservesRun(t *testing.T) {
	s, command, _ := productionRouteFixture(t)
	a, fast := roleFastChoice(t, s, command.Prepared.ID)
	check := RoleRouteCheck{Provider: a.Provider, Protocol: a.Protocol, Model: a.Models[0].ID, Effort: "high", Tier: fast.ID, Policy: RolePolicyReference{"openai", "1"}, Accounts: map[AccountID]string{a.ID: a.CatalogRevision}}
	valid, err := s.ValidateRoleRoute(context.Background(), check)
	if err != nil || !valid.Valid {
		t.Fatalf("observed Fast not selectable: %+v %v", valid, err)
	}
	check.Tier = "fast"
	invalid, err := s.ValidateRoleRoute(context.Background(), check)
	if err != nil || invalid.Valid {
		t.Fatal("UI alias admitted without catalog evidence")
	}
	check.Tier = ""
	standard, err := s.ValidateRoleRoute(context.Background(), check)
	if err != nil || !standard.Valid || command.Request.Tier != "priority" {
		t.Fatal("standard validation rewrote an existing Run binding")
	}
}
