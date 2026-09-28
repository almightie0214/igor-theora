package crew

import (
	"context"
	"path/filepath"
	"testing"
)

func TestQueryCurrentWorkRegistryProjectsEligibleProfiles(t *testing.T) {
	ctx := context.Background()
	_, store := openTestStore(t, filepath.Join(t.TempDir(), "work-registry.sqlite"))
	c := snapshotFixture(t)
	c.Registry.Agents = append(c.Registry.Agents,
		Agent{ID: "b", Role: RoleReviewer, Tools: c.Registry.Agents[0].Tools},
		Agent{ID: "incomplete", Role: RoleImplementer},
	)
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	got, err := store.QueryCurrentWorkRegistry(ctx, c.Project)
	if err != nil {
		t.Fatal(err)
	}
	assertWorkRegistryProjection(t, got, c.Project, first)

	c.Command, c.ExpectedRevision = "two", first.Revision
	c.Registry.Agents = c.Registry.Agents[1:]
	second, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	got, err = store.QueryCurrentWorkRegistry(ctx, c.Project)
	if err != nil || got.Revision != second.Revision || len(got.Candidates) != 1 || got.Candidates[0].Agent != "b" {
		t.Fatal("projection did not follow current revision", got, err)
	}
}

func assertWorkRegistryProjection(t *testing.T, got WorkRegistry, project ProjectKey, revision ConfigRevision) {
	t.Helper()
	if got.Project != project || got.Revision != revision.Revision || got.Digest != revision.Digest {
		t.Fatal("current identity changed", got)
	}
	if len(got.Candidates) != 2 {
		t.Fatal("eligible candidate count", got.Candidates)
	}
	if got.Candidates[0].Agent != "a" || got.Candidates[1].Agent != "b" {
		t.Fatal("eligible candidates not stable", got.Candidates)
	}
	first := got.Candidates[0]
	if first.Role != RoleReviewer || first.Output != OutputReview || first.Skills == "" || first.Tools == "" {
		t.Fatal("incomplete work projection", got.Candidates)
	}
}
