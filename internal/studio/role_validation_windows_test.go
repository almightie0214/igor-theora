package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestRoleRouteValidationStoredCatalog(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "roles.sqlite"))
	a, _ := observedAccount(t, s, "one")
	ctx := context.Background()
	c := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: []Capability{Text, NativeTools}}
	result, err := s.ValidateRoleRoute(ctx, c)
	if err != nil || !result.Valid || len(result.Catalogs) != 1 {
		t.Fatalf("valid route: %+v %v", result, err)
	}
	wire, err := json.Marshal(result)
	var decoded struct{ Issues []RoleRouteIssue }
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.Issues == nil {
		t.Fatalf("successful browser validation requires an issues array: %s", wire)
	}
	before, err := s.Account(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	c.Model = "unobserved-model"
	result, err = s.ValidateRoleRoute(ctx, c)
	if err != nil || result.Valid || result.Issues[0].Code != "unsupported_model_capability_options_or_stale_catalog" {
		t.Fatalf("model: %+v %v", result, err)
	}
	c.Model = "observed-alias"
	c.Required = []Capability{"not-implemented"}
	result, err = s.ValidateRoleRoute(ctx, c)
	if err != nil || result.Valid {
		t.Fatalf("capability: %+v %v", result, err)
	}
	after, err := s.Account(ctx, a.ID)
	if err != nil || before.Revision != after.Revision {
		t.Fatal("validation mutated account")
	}
}

func TestRoleRouteValidationInactiveAccount(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "inactive-role.sqlite"))
	a, _ := observedAccount(t, s, "one")
	ctx := context.Background()
	c := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: []Capability{Text}}
	_, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disable-for-validation", ID: a.ID, ExpectedRevision: a.Revision, Action: "disable"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.ValidateRoleRoute(ctx, c)
	if err != nil || result.Valid || result.Issues[0].Code != "account_inactive" {
		t.Fatalf("inactive: %+v %v", result, err)
	}
	// A newly logged-in global account can serve the unchanged model preference.
	b, _ := observedAccount(t, s, "two")
	result, err = s.ValidateRoleRoute(ctx, c)
	if err != nil || !result.Valid || len(result.Catalogs) != 1 || result.Catalogs[0].Account != b.ID {
		t.Fatalf("healthy global account not used: %+v %v", result, err)
	}
}
