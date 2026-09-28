package crew

import (
	"context"
	"path/filepath"
	"reflect"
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
	if got.Project != c.Project || got.Revision != first.Revision || got.Digest != first.Digest {
		t.Fatal("current identity changed", got)
	}
	if ids := []AgentID{got.Candidates[0].Agent, got.Candidates[1].Agent}; !reflect.DeepEqual(ids, []AgentID{"a", "b"}) {
		t.Fatal("eligible candidates not stable", ids)
	}
	if len(got.Candidates) != 2 || got.Candidates[0].Role != RoleReviewer || got.Candidates[0].Output != OutputReview ||
		got.Candidates[0].Skills == "" || got.Candidates[0].Tools == "" {
		t.Fatal("incomplete work projection", got.Candidates)
	}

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
