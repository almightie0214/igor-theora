package crew

import (
	"context"
	"crypto/sha256"
	"path/filepath"
	"reflect"
	"testing"
)

func snapshotFixture(t *testing.T) PublishCommand {
	t.Helper()
	repository := t.TempDir()
	content := "review contract\r\n"
	body := "inert skill\n"
	ref := SkillReference{ID: "review", Revision: "v1"}
	tools := []ToolID{"workspace.read"}
	return PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion,
		Registry:  Registry{Roles: DefaultRoles(), Agents: []Agent{{ID: "a", Role: RoleReviewer}}, Profiles: []AgentProfile{{ID: "profile", Agent: "a", Role: RoleReviewer, Output: OutputReview, Tendency: TendencyDeep}}},
		Contracts: []RoleContract{{Role: RoleReviewer, Repository: repository, Path: "roles/reviewer/agent.md", Content: content, Digest: sha256.Sum256([]byte(content))}}, Routes: []RoleRoutePreference{routeFixture()},
		Materials: []ProfileMaterial{{Profile: "profile", Skills: SkillResolution{Catalog: []SkillMetadata{{Reference: ref, Description: "review", Path: "skills/review.md", BodyDigest: sha256.Sum256([]byte(body))}}, Bodies: []SkillBody{{Reference: ref, Repository: repository, Path: "skills/review.md", Content: body, Digest: sha256.Sum256([]byte(body))}}}, ToolCatalog: tools, Authority: ToolAuthority{Agent: tools}, Scopes: ToolScopes{Project: tools, RoomVisibility: tools, Origin: tools, ActiveCapabilities: tools}}}}
}

func TestSnapshotReproduce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "snapshot.sqlite")
	db, store := openTestStore(t, path)
	c := snapshotFixture(t)
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	req := ResolveRequest{Project: "p", Revision: first.Revision, ConfigDigest: first.Digest, Profile: "profile", Tools: []ToolID{"workspace.read"}}
	snapshot, err := store.Resolve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	material := snapshot.Material()
	if material.Contract.Content != c.Contracts[0].Content || material.Skills.Bodies[0].Content != "inert skill\n" || !snapshot.EffectiveTools().Allows("workspace.read") {
		t.Fatal("missing material")
	}
	material.Skills.Catalog[0].Description = "mutated"
	material.Route.ApprovedPool[0] = "mutated"
	if reflect.DeepEqual(material, snapshot.Material()) {
		t.Fatal("mutable snapshot")
	}
	c.Command, c.ExpectedRevision = "two", 1
	c.Routes[0].Model = "new-model"
	c.Materials[0].Authority.Agent = nil
	if _, err := store.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, store = openTestStore(t, path)
	again, err := store.Resolve(ctx, req)
	if err != nil || snapshot.Digest() != again.Digest() || !reflect.DeepEqual(snapshot.Material(), again.Material()) {
		t.Fatalf("history: %v", err)
	}
	for _, change := range []func(*ResolveRequest){
		func(r *ResolveRequest) { r.Project = "foreign" },
		func(r *ResolveRequest) { r.ConfigDigest = Digest{} },
		func(r *ResolveRequest) { r.Profile = "missing" },
		func(r *ResolveRequest) { r.Tools = []ToolID{"workspace.write"} },
	} {
		bad := req
		change(&bad)
		if _, err := store.Resolve(ctx, bad); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
}

func TestSnapshotBindingAndCanonicalRequest(t *testing.T) {
	ctx := context.Background()
	_, store := openTestStore(t, filepath.Join(t.TempDir(), "binding.sqlite"))
	c := snapshotFixture(t)
	r, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	req := ResolveRequest{Project: "p", Revision: 1, ConfigDigest: r.Digest, Profile: "profile", Tools: []ToolID{"workspace.read"}}
	first, err := store.Resolve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	req.Tools = append(req.Tools, "workspace.read")
	again, err := store.Resolve(ctx, req)
	if err != nil || again.Digest() != first.Digest() {
		t.Fatal("noncanonical request", err)
	}
	req.Tools = nil
	empty, err := store.Resolve(ctx, req)
	if err != nil || empty.EffectiveTools().Allows("workspace.read") || empty.Digest() == first.Digest() {
		t.Fatal("empty authority", err)
	}
	c.Project = "foreign"
	if _, err := store.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	req.Project = "foreign"
	if _, err := store.Resolve(ctx, req); err == nil {
		t.Fatal("foreign digest accepted")
	}
	c.Project, c.Command, c.ExpectedRevision = "p", "incomplete", 1
	c.Contracts = nil
	r, err = store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	req.Project, req.Revision, req.ConfigDigest = "p", r.Revision, r.Digest
	if _, err := store.Resolve(ctx, req); err == nil {
		t.Fatal("missing contract accepted")
	}
}

func TestSnapshotRejectsInvalidMaterial(t *testing.T) {
	for name, change := range map[string]func(*PublishCommand){
		"profile":   func(c *PublishCommand) { c.Materials[0].Profile = "missing" },
		"duplicate": func(c *PublishCommand) { c.Materials = append(c.Materials, c.Materials[0]) },
		"body":      func(c *PublishCommand) { c.Materials[0].Skills.Bodies[0].Content = "changed" },
		"reference": func(c *PublishCommand) { c.Materials[0].Skills.Bodies[0].Reference.Revision = "v2" },
	} {
		t.Run(name, func(t *testing.T) {
			db, store := openTestStore(t, filepath.Join(t.TempDir(), "reject.sqlite"))
			c := snapshotFixture(t)
			change(&c)
			if _, err := store.Publish(context.Background(), c); err == nil {
				t.Fatal("accepted")
			}
			var count int
			if err := db.QueryRow("SELECT count(*) FROM crew_revisions").Scan(&count); err != nil || count != 0 {
				t.Fatal("partial write", err)
			}
		})
	}
}
