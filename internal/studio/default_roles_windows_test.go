package studio

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestDefaultRolesUseSupportedApplicationOutputContract(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "default-roles.sqlite"))
	observedAccount(t, s, "default-role-account")
	for _, role := range crew.DefaultRoles() {
		var required []Capability
		for _, capability := range role.RequiredCapabilities {
			required = append(required, Capability(capability))
		}
		check := RoleRouteCheck{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", Required: required}
		result, err := s.ValidateRoleRoute(context.Background(), check)
		if err != nil || !result.Valid {
			t.Fatal("canonical Role cannot use supported text/native-tool route", role.ID, result, err)
		}
		check.Required = append(check.Required, "structured_output")
		result, err = s.ValidateRoleRoute(context.Background(), check)
		if err != nil || result.Valid {
			t.Fatal("explicit native structured_output was silently downgraded", role.ID, result, err)
		}
	}
}
