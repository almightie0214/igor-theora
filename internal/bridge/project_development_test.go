package bridge

import (
	"reflect"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectRoleUsesCrewEffectiveAuthority(t *testing.T) {
	for _, name := range []string{"reviewer", "deny", "scope", "process-disabled", "process-enabled"} {
		t.Run(name, func(t *testing.T) {
			role := crew.RoleImplementer
			if name == "reviewer" {
				role = crew.RoleReviewer
			}
			all := []crew.ToolID{"workspace.read", "source.read", "workspace.write", "workspace.patch", "process.run"}
			m := crew.ToolPolicy{ToolCatalog: all, Authority: crew.ToolAuthority{Agent: all}, Scopes: crew.ToolScopes{Project: all, RoomVisibility: all, Origin: all, ActiveCapabilities: all}}
			want := []crew.ToolID{"process.run", "source.read", "workspace.patch", "workspace.read", "workspace.write"}
			switch name {
			case "reviewer":
				want = []crew.ToolID{"source.read", "workspace.read"}
			case "deny":
				m.Authority.Deny = []crew.ToolID{"workspace.write"}
				m.Scopes.Deny = []crew.ToolID{"workspace.patch"}
				want = []crew.ToolID{"process.run", "source.read", "workspace.read"}
			case "scope":
				m.Scopes.Origin = []crew.ToolID{"workspace.read"}
				want = []crew.ToolID{"workspace.read"}
			case "process-disabled":
				want = []crew.ToolID{"source.read", "workspace.patch", "workspace.read", "workspace.write"}
			}
			current := crew.ConfigRevision{Registry: crew.Registry{Roles: crew.DefaultRoles(), Agents: []crew.Agent{{ID: "agent", Role: role, Tools: m}}}}
			current.Contracts = []crew.RoleContract{{Role: role}}
			current.Routes = []crew.RoleRoutePreference{{Role: role}}
			request, err := crew.WorkRequest(current, role, "")
			var ceiling []string
			for _, tool := range request.Tools {
				ceiling = append(ceiling, string(tool))
			}
			var got []crew.ToolID
			for _, tool := range studio.WorkToolNames(ceiling, "agent", name != "process-disabled") {
				got = append(got, crew.ToolID(tool))
			}
			profile := request.Agent
			slices.Sort(got)
			if err != nil || profile != "agent" || !reflect.DeepEqual(got, want) {
				t.Fatal("effective authority changed", profile, got, want, err)
			}
		})
	}
}
