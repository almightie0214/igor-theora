package crew

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPublishValidationAndProjectScope(t *testing.T) {
	ctx := context.Background()
	db, s := openTestStore(t, filepath.Join(t.TempDir(), "scope.sqlite"))
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: 1, Registry: registryFixture()}
	original := registryFixture()
	first, err := s.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Registry, original) {
		t.Fatal("publish mutated input")
	}
	first.Registry.Roles[0].ID = "mutated"
	again, err := s.Query(ctx, "p", 1)
	if err != nil || again.Registry.Roles[0].ID == "mutated" {
		t.Fatal("query aliases caller", err)
	}
	c.Project = "other"
	other, err := s.Publish(ctx, c)
	if err != nil || other.Revision != 1 || other.Digest == first.Digest {
		t.Fatalf("project binding: %+v %v", other, err)
	}
	c.Project, c.Command, c.ExpectedRevision = "p", "invalid", 1
	c.Registry.Agents[0].Role = "missing"
	if _, err := s.Publish(ctx, c); err == nil {
		t.Fatal("accepted invalid reference")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM crew_receipts").Scan(&count); err != nil || count != 2 {
		t.Fatalf("partial receipt %d: %v", count, err)
	}
}
