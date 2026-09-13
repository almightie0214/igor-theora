package crew

import (
	"path/filepath"
	"strings"
	"testing"
)

// The normal bootstrap loader must find every shipped Role in the repository;
// a test-created contract cannot establish production supply completeness.
func TestDefaultRuntimeRoleContracts(t *testing.T) {
	var selected []RoleID
	wanted := map[RoleID]OutputContract{}
	for _, role := range DefaultRoles() {
		selected = append(selected, role.ID)
		wanted[role.ID] = role.Output
	}
	contracts, err := LoadRoleContracts(filepath.Join("..", ".."), selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != len(selected) {
		t.Fatal("missing production Role contract")
	}
	for _, c := range contracts {
		output, ok := wanted[c.Role]
		if !ok || !strings.Contains(c.Content, string(output)) {
			t.Fatal("Role output contract is absent", c.Role)
		}
		delete(wanted, c.Role)
	}
	if len(wanted) != 0 {
		t.Fatal("production Role supply incomplete", wanted)
	}
}
