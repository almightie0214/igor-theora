package bridge

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func crewRuntimeFixture(t *testing.T) crew.PublishCommand {
	t.Helper()
	command := crew.PublishCommand{Project: "project", Command: "configure", SchemaVersion: crew.ConfigSchemaVersion}
	command.Registry.Roles = crew.DefaultRoles()
	for _, role := range command.Registry.Roles {
		id := string(role.ID)
		tools := []crew.ToolID{"workspace.read"}
		content := id + " contract\n"
		command.Registry.Agents = append(command.Registry.Agents, crew.Agent{ID: crew.AgentID(id), Role: role.ID})
		command.Registry.Profiles = append(command.Registry.Profiles, crew.AgentProfile{
			ID: crew.ProfileID(id), Agent: crew.AgentID(id), Role: role.ID, Output: role.Output, Tendency: role.Tendency,
		})
		command.Contracts = append(command.Contracts, crew.RoleContract{Role: role.ID, Repository: t.TempDir(),
			Path: "roles/" + id + "/agent.md", Content: content, Digest: sha256.Sum256([]byte(content))})
		command.Routes = append(command.Routes, crew.RoleRoutePreference{Role: role.ID, Provider: "provider", Model: "model",
			Protocol: "fixture-protocol", Effort: "high", LocalReserveTokens: 16000, CatalogRevisions: map[crew.AccountID]string{"account": "catalog"}, FixedAccount: "account", Policy: crew.RoutePolicyReference{ID: "policy", Revision: "1"}})
		command.Materials = append(command.Materials, crew.ProfileMaterial{Profile: crew.ProfileID(id), ToolCatalog: tools,
			Authority: crew.ToolAuthority{Agent: tools}, Scopes: crew.ToolScopes{
				Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools,
			}})
	}
	return command
}

func TestRuntimeCrewRoleSnapshotsReopen(t *testing.T) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	command := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range crew.DefaultRoles() {
		t.Run(string(role.ID), func(t *testing.T) {
			req := crew.ResolveRequest{Project: command.Project, Revision: revision.Revision,
				ConfigDigest: revision.Digest, Profile: crew.ProfileID(role.ID), Tools: []crew.ToolID{"workspace.read"}}
			before, err := rt.root.crew.Resolve(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if before.Material().Role.ID != role.ID || !before.EffectiveTools().Allows("workspace.read") {
				t.Fatal("missing role material")
			}
			if err := rt.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := rt.root.crew.Resolve(ctx, req); !errors.Is(err, crew.ErrRuntimeUnavailable) {
				t.Fatalf("Crew still admitted after close: %v", err)
			}
			rt, err = openRuntime(ctx, config)
			if err != nil {
				t.Fatal(err)
			}
			after, err := rt.root.crew.Resolve(ctx, req)
			if err != nil || before.Digest() != after.Digest() || !reflect.DeepEqual(before.Material(), after.Material()) {
				t.Fatalf("snapshot changed after reopen: %v", err)
			}
		})
	}
	replayed, err := rt.root.crew.Publish(ctx, command)
	if err != nil || !reflect.DeepEqual(revision, replayed) {
		t.Fatalf("receipt changed after reopen: %v", err)
	}
}
