package bridge

import (
	"reflect"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestProjectRoleUsesCrewEffectiveAuthority(t *testing.T) {
	for _, name := range []string{"reviewer", "deny", "scope", "process-disabled", "process-enabled"} {
		t.Run(name, func(t *testing.T) {
			role := crew.RoleImplementer
			if name == "reviewer" {
				role = crew.RoleReviewer
			}
			all := []crew.ToolID{"workspace.read", "source.read", "workspace.write", "workspace.patch", "process.run"}
			m := crew.ProfileMaterial{Profile: "profile", ToolCatalog: all, Authority: crew.ToolAuthority{Agent: all}, Scopes: crew.ToolScopes{Project: all, RoomVisibility: all, Origin: all, ActiveCapabilities: all}}
			want := []crew.ToolID{"process.run", "source.read", "workspace.patch", "workspace.read", "workspace.write"}
			switch name {
			case "reviewer":
				want = []crew.ToolID{"workspace.read"}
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
			current := crew.ConfigRevision{Registry: crew.Registry{Profiles: []crew.AgentProfile{{ID: "profile", Role: role}}}, Materials: []crew.ProfileMaterial{m}}
			profile, got, err := projectRole(current, role, name != "process-disabled")
			slices.Sort(got)
			if err != nil || profile != "profile" || !reflect.DeepEqual(got, want) {
				t.Fatal("effective authority changed", profile, got, want, err)
			}
		})
	}
}
