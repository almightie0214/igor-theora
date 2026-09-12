package crew

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoleAgentsShareSkillsAndKeepOwnAuthority(t *testing.T) {
	ctx := context.Background()
	_, store := openTestStore(t, filepath.Join(t.TempDir(), "agents.sqlite"))
	c := snapshotFixture(t)
	second := c.Registry.Agents[0]
	second.ID = "b"
	second.Tools.Authority.Agent = nil
	c.Registry.Agents = append(c.Registry.Agents, second)
	r, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	request := ResolveRequest{Project: r.Project, Revision: r.Revision, ConfigDigest: r.Digest, Agent: "a"}
	a, err := store.Resolve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	request.Agent = "b"
	b, err := store.Resolve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Material().Role, b.Material().Role) || len(b.Material().Role.Skills.Bodies) != 1 {
		t.Fatal("same Role did not resolve the same exact Skills")
	}
	request.Tools = []ToolID{"workspace.read"}
	if _, err := store.Resolve(ctx, request); err == nil {
		t.Fatal("Agent inherited another Agent's grant")
	}
	if a.Material().Agent.ID == b.Material().Agent.ID || a.Digest() == b.Digest() {
		t.Fatal("lost Agent identity")
	}
}

func TestSelectRoleAgentUsesStableIdentityOrder(t *testing.T) {
	r := registryFixture()
	r.Agents = []Agent{{ID: "z", Role: RoleReviewer}, {ID: "a", Role: RoleReviewer}}
	before := append([]Agent(nil), r.Agents...)
	a, err := SelectRoleAgent(r, RoleReviewer)
	if err != nil || a.ID != "a" || !reflect.DeepEqual(r.Agents, before) {
		t.Fatal(a, err)
	}
	if _, err := SelectRoleAgent(r, RoleImplementer); err == nil {
		t.Fatal("selected an unrelated Role")
	}
}
