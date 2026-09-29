package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestRepairAuthorityUsesTheSelectedFixer(t *testing.T) {
	read := repairAuthorityAgent("a", []crew.ToolID{"workspace.read"})
	write := repairAuthorityAgent("b", []crew.ToolID{"workspace.read", "workspace.write"})
	r := crew.Registry{Roles: crew.DefaultRoles(), Agents: []crew.Agent{write, read}}
	allowed, err := repairActionAuthority(r, crew.SnapshotMaterial{}, flow.ConflictIsolatedFixer)
	if err != nil || allowed {
		t.Fatal("unselected writer authorized selected read-only Fixer", err)
	}
	r.Agents[1] = repairAuthorityAgent("a", []crew.ToolID{"workspace.read", "workspace.write"})
	allowed, err = repairActionAuthority(r, crew.SnapshotMaterial{}, flow.ConflictIsolatedFixer)
	if err != nil || !allowed {
		t.Fatal("selected Fixer authority unavailable", err)
	}
	original := crew.SnapshotMaterial{Agent: r.Agents[0], Role: crew.Role{ID: crew.RoleFixer}, Tools: []crew.ToolID{"workspace.read", "workspace.write"}}
	r.Agents[0].Role = crew.RoleReviewer
	allowed, err = repairActionAuthority(r, original, flow.ConflictOriginalImplementer)
	if err != nil || !allowed {
		t.Fatal("current same-role replacement could not retain the Session", err)
	}
	r.Agents[1].Role = crew.RoleReviewer
	allowed, err = repairActionAuthority(r, original, flow.ConflictOriginalImplementer)
	if err != nil || allowed {
		t.Fatal("different-role agents authorized the retained work", err)
	}
}

func repairAuthorityAgent(id crew.AgentID, tools []crew.ToolID) crew.Agent {
	return crew.Agent{ID: id, Role: crew.RoleFixer, Tools: crew.ToolPolicy{ToolCatalog: []crew.ToolID{"workspace.read", "workspace.write"}, Authority: crew.ToolAuthority{Agent: tools}, Scopes: crew.ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}}}
}
