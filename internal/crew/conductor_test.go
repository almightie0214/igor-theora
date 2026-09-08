package crew

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func conductorTools() []ToolID {
	return []ToolID{"incident.read", "workspace.read", "workspace.diff", "repair.propose"}
}

func TestConductorAuthority(t *testing.T) {
	allowed := conductorTools()
	forbidden := []ToolID{"workspace.write", "process.run", "git.commit", "git.merge", "git.push", "graph.apply", "task.supersede", "review.submit", "node.result.submit", "staffing.request", "unknown.read"}
	all := append(append([]ToolID{}, allowed...), forbidden...)
	for _, grant := range []ToolAuthority{{Common: all}, {Role: all}, {Agent: all}} {
		tools, err := ResolveEffectiveTools("maestro-conductor", all, grant, ToolScopes{all, all, all, all, nil})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range forbidden {
			if tools.Allows(id) {
				t.Fatalf("Conductor gained forbidden tool %q", id)
			}
		}
		for _, id := range allowed {
			if !tools.Allows(id) {
				t.Fatalf("Conductor lost allowed tool %q", id)
			}
		}
	}
}

func TestConductorScopesCannotGrant(t *testing.T) {
	all := conductorTools()
	for name, change := range map[string]func(*ToolAuthority, *ToolScopes){
		"no grant":       func(a *ToolAuthority, _ *ToolScopes) { a.Agent = nil },
		"authority deny": func(a *ToolAuthority, _ *ToolScopes) { a.Deny = all },
		"scope deny":     func(_ *ToolAuthority, s *ToolScopes) { s.Deny = all },
		"project":        func(_ *ToolAuthority, s *ToolScopes) { s.Project = nil },
		"room":           func(_ *ToolAuthority, s *ToolScopes) { s.RoomVisibility = nil },
		"origin":         func(_ *ToolAuthority, s *ToolScopes) { s.Origin = nil },
		"capabilities":   func(_ *ToolAuthority, s *ToolScopes) { s.ActiveCapabilities = nil },
	} {
		t.Run(name, func(t *testing.T) {
			a, s := ToolAuthority{Agent: all}, ToolScopes{all, all, all, all, nil}
			change(&a, &s)
			got, err := ResolveEffectiveTools(RoleConductor, all, a, s)
			if err != nil || len(got.Tools()) != 0 {
				t.Fatalf("scope/deny bypass: %v, %v", got.Tools(), err)
			}
		})
	}
}

func TestConductorContractExample(t *testing.T) {
	contracts, err := LoadRoleContracts(filepath.Join("..", ".."), []RoleID{RoleConductor})
	if err != nil {
		t.Fatal(err)
	}
	_, block, ok := strings.Cut(contracts[0].Content, "```json\n")
	if !ok {
		t.Fatal("missing structured example")
	}
	raw, _, ok := strings.Cut(block, "\n```")
	if !ok {
		t.Fatal("unterminated structured example")
	}
	var proposal RepairProposal
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proposal); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRepairProposal(proposal); err != nil {
		t.Fatal(err)
	}
}

func TestConductorSnapshot(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "conductor.sqlite")
	db, store := openTestStore(t, path)
	c := snapshotFixture(t)
	c.Registry.Agents[0].Role = "maestro-conductor"
	c.Registry.Profiles[0].Role = "maestro-conductor"
	c.Registry.Profiles[0].Output = "repair_proposal"
	contracts, err := LoadRoleContracts(filepath.Join("..", ".."), []RoleID{"maestro-conductor"})
	if err != nil {
		t.Fatal(err)
	}
	c.Contracts = contracts
	c.Routes[0].Role = "maestro-conductor"
	tools := conductorTools()
	all := append(append([]ToolID{}, tools...), "workspace.write", "graph.apply", "process.run")
	c.Materials[0] = ProfileMaterial{Profile: "profile", ToolCatalog: all, Authority: ToolAuthority{Agent: all}, Scopes: ToolScopes{all, all, all, all, nil}}
	r, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	req := ResolveRequest{Project: c.Project, Revision: r.Revision, ConfigDigest: r.Digest, Profile: "profile", Tools: tools}
	snapshot, err := store.Resolve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	m := snapshot.Material()
	if m.Role.ID != "maestro-conductor" || m.Profile.Output != "repair_proposal" || m.Contract.Digest != contracts[0].Digest || !reflect.DeepEqual(m.Route, r.Routes[0]) {
		t.Fatal("lost role/contract/model reference")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, store = openTestStore(t, path)
	again, err := store.Resolve(ctx, req)
	if err != nil || again.Digest() != snapshot.Digest() {
		t.Fatalf("reopen snapshot: %v", err)
	}
	for _, id := range []ToolID{"workspace.write", "graph.apply", "process.run"} {
		bad := req
		bad.Tools = []ToolID{id}
		if _, err := store.Resolve(ctx, bad); err == nil {
			t.Fatalf("snapshot admitted %q", id)
		}
	}
	c.Command, c.ExpectedRevision, c.Routes = "missing-route", r.Revision, nil
	r, err = store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	req.Revision, req.ConfigDigest = r.Revision, r.Digest
	if _, err := store.Resolve(ctx, req); err == nil {
		t.Fatal("Conductor resolved without explicit role model route")
	}
}
