package studio

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRoleRoutePolicyValidation(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "role-policy.sqlite"))
	a, observed := observedAccount(t, s, "one")
	ctx := context.Background()
	_, err := s.PublishRotation(ctx, PolicyCaller{"operator", true}, RotationCommand{Command: "policy", Provider: "openai", Mode: RotationContinuity})
	if err != nil {
		t.Fatal(err)
	}
	for _, policy := range []struct{ ID, Revision string }{{"bogus", "1"}, {"openai", "abc"}, {"openai", "0"}, {"openai", "-1"}, {"openai", "18446744073709551616"}, {"openai", "2"}} {
		t.Run(policy.ID+policy.Revision, func(t *testing.T) {
			c := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: []Capability{Text}, Accounts: map[AccountID]string{a.ID: observed.Catalog.Revision}}
			c.Policy = RolePolicyReference(policy)
			result, err := s.ValidateRoleRoute(ctx, c)
			if err != nil || result.Valid || len(result.Issues) == 0 {
				t.Fatalf("invalid policy accepted: %+v %v", result, err)
			}
		})
	}
}

func roleValidationPolicy(t *testing.T, s *Store) RolePolicyReference {
	t.Helper()
	_, err := s.PublishRotation(context.Background(), PolicyCaller{"operator", true}, RotationCommand{Command: "policy", Provider: "openai", Mode: RotationContinuity})
	if err != nil {
		t.Fatal(err)
	}
	return RolePolicyReference{ID: "openai", Revision: "1"}
}

func TestRoleRouteValidationStoredCatalog(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "roles.sqlite"))
	a, observed := observedAccount(t, s, "one")
	ctx := context.Background()
	c := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: []Capability{Text, NativeTools}, Accounts: map[AccountID]string{a.ID: observed.Catalog.Revision}}
	c.Policy = roleValidationPolicy(t, s)
	result, err := s.ValidateRoleRoute(ctx, c)
	if err != nil || !result.Valid || len(result.Catalogs) != 1 {
		t.Fatalf("valid route: %+v %v", result, err)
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
	a, observed := observedAccount(t, s, "one")
	ctx := context.Background()
	c := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: []Capability{Text}, Accounts: map[AccountID]string{a.ID: observed.Catalog.Revision}}
	c.Policy = roleValidationPolicy(t, s)
	_, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disable-for-validation", ID: a.ID, ExpectedRevision: a.Revision, Action: "disable"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.ValidateRoleRoute(ctx, c)
	if err != nil || result.Valid || result.Issues[0].Code != "account_inactive" {
		t.Fatalf("inactive: %+v %v", result, err)
	}
}
