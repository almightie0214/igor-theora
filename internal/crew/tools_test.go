package crew

import (
	"reflect"
	"testing"
)

func TestEffectiveToolsIntersection(t *testing.T) {
	all := []ToolID{"workspace.read", "workspace.diff", "review.submit", "workspace.write", "process.run"}
	cases := []struct {
		name      string
		role      RoleID
		authority ToolAuthority
		scopes    ToolScopes
		want      []ToolID
	}{
		{"reviewer write and process excluded", RoleReviewer, ToolAuthority{Common: all}, ToolScopes{all, all, all, all, nil}, []ToolID{"review.submit", "workspace.diff", "workspace.read"}},
		{"union and duplicate grants", RoleImplementer, ToolAuthority{Common: all[:1], Role: all[1:2], Agent: all[:1]}, ToolScopes{all, all, all, all, nil}, []ToolID{"workspace.diff", "workspace.read"}},
		{"authority deny wins", RoleFixer, ToolAuthority{Common: all, Agent: all, Deny: all[3:]}, ToolScopes{all, all, all, all, nil}, []ToolID{"review.submit", "workspace.diff", "workspace.read"}},
		{"scope deny wins", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all, all, all, all, all}, nil},
		{"project narrows", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all[:1], all, all, all, nil}, all[:1]},
		{"room narrows", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all, all[:1], all, all, nil}, all[:1]},
		{"node narrows", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all, all, all[:1], all, nil}, all[:1]},
		{"capability narrows", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all, all, all, all[:1], nil}, all[:1]},
		{"missing scope fails closed", RoleImplementer, ToolAuthority{Agent: all}, ToolScopes{all, all, nil, all, nil}, nil},
		{"scope cannot grant", RoleImplementer, ToolAuthority{}, ToolScopes{all, all, all, all, nil}, nil},
		{"unregistered excluded", RoleImplementer, ToolAuthority{Agent: []ToolID{"unknown"}}, ToolScopes{[]ToolID{"unknown"}, []ToolID{"unknown"}, []ToolID{"unknown"}, []ToolID{"unknown"}, nil}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveEffectiveTools(tc.role, all, tc.authority, tc.scopes)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Tools(), tc.want) {
				t.Fatalf("got %v, want %v", got.Tools(), tc.want)
			}
			for _, id := range all {
				want := false
				for _, allowed := range tc.want {
					want = want || id == allowed
				}
				if got.Allows(id) != want {
					t.Fatalf("Allows(%q) differs from list", id)
				}
			}
			if got.Allows("unknown") {
				t.Fatal("unknown tool allowed")
			}
		})
	}
}

func TestEffectiveToolsImmutable(t *testing.T) {
	ids := []ToolID{"workspace.read", "workspace.diff"}
	got, err := ResolveEffectiveTools(RoleReviewer, ids, ToolAuthority{Agent: ids}, ToolScopes{ids, ids, ids, ids, nil})
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] != "workspace.read" {
		t.Fatal("input sorted in place")
	}
	ids[0] = "workspace.write"
	out := got.Tools()
	out[0] = "workspace.write"
	if !got.Allows("workspace.read") || got.Allows("workspace.write") {
		t.Fatal("mutable result alias")
	}
	var zero EffectiveToolSet
	if zero.Allows("workspace.read") || len(zero.Tools()) != 0 {
		t.Fatal("zero value must deny all")
	}
}

func TestEffectiveToolsInvalidInput(t *testing.T) {
	cases := []struct {
		name      string
		role      RoleID
		catalog   []ToolID
		authority ToolAuthority
		scopes    ToolScopes
	}{
		{"empty role", "", nil, ToolAuthority{}, ToolScopes{}},
		{"duplicate catalog", RoleReviewer, []ToolID{"read", "read"}, ToolAuthority{}, ToolScopes{}},
		{"invalid catalog", RoleReviewer, []ToolID{"bad tool"}, ToolAuthority{}, ToolScopes{}},
		{"invalid grant", RoleReviewer, nil, ToolAuthority{Common: []ToolID{""}}, ToolScopes{}},
		{"invalid deny", RoleReviewer, nil, ToolAuthority{Deny: []ToolID{"\xff"}}, ToolScopes{}},
		{"invalid scope", RoleReviewer, nil, ToolAuthority{}, ToolScopes{Project: []ToolID{"bad tool"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveEffectiveTools(tc.role, tc.catalog, tc.authority, tc.scopes)
			if err == nil || len(got.Tools()) != 0 {
				t.Fatalf("expected error without partial result: %v %v", got, err)
			}
		})
	}
}
