package crew

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func routeFixture() RoleRoutePreference {
	return RoleRoutePreference{Role: RoleReviewer, Provider: "provider", Model: "model", Protocol: "fixture-protocol", Effort: "high", LocalReserveTokens: 16000, CatalogRevisions: map[AccountID]string{"account-a": "catalog-a", "account-b": "catalog-b"}, RequiredCapabilities: []Capability{"tool_call", "structured_output"}, ApprovedPool: []AccountID{"account-b", "account-a"}, Policy: RoutePolicyReference{ID: "rotation", Revision: "1"}}
}

func TestRouteRevisionReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "routes.sqlite")
	db, store := openTestStore(t, path)
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion, Registry: Registry{Roles: DefaultRoles()}, Routes: []RoleRoutePreference{routeFixture()}}
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Routes[0].ApprovedPool[0], c.Routes[0].ApprovedPool[1] = c.Routes[0].ApprovedPool[1], c.Routes[0].ApprovedPool[0]
	c.Routes[0].RequiredCapabilities[0], c.Routes[0].RequiredCapabilities[1] = c.Routes[0].RequiredCapabilities[1], c.Routes[0].RequiredCapabilities[0]
	replay, err := store.Publish(ctx, c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	c.Routes[0].Model = "new-model"
	if _, err := store.Publish(ctx, c); !errors.Is(err, ErrCommandConflict) {
		t.Fatalf("conflict: %v", err)
	}
	c.Command, c.ExpectedRevision = "two", 1
	c.Routes[0].ApprovedPool = nil
	c.Routes[0].FixedAccount = "account-a"
	c.Routes[0].CatalogRevisions = map[AccountID]string{"account-a": "catalog-a"}
	c.Routes[0].Policy.Revision = "2"
	second, err := store.Publish(ctx, c)
	if err != nil || second.Revision != 2 || second.Digest == first.Digest {
		t.Fatalf("new revision: %+v %v", second, err)
	}
	if first.Routes[0].Model != "model" || first.Routes[0].Policy.Revision != "1" {
		t.Fatal("old material changed")
	}
	second.Routes[0].FixedAccount = "caller-mutation"
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	assertRouteHistory(t, path, first)
}

func assertRouteHistory(t *testing.T, path string, first ConfigRevision) {
	t.Helper()
	ctx := context.Background()
	_, store := openTestStore(t, path)
	old, err := store.Query(ctx, "p", 1)
	if err != nil || !reflect.DeepEqual(first, old) {
		t.Fatalf("history: %+v %v", old, err)
	}
	current, err := store.Query(ctx, "p", 2)
	if err != nil || current.Routes[0].FixedAccount != "account-a" {
		t.Fatalf("detached: %+v %v", current, err)
	}
	if _, err := store.Query(ctx, "foreign", 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestRouteRejectsInvalidWithoutWrite(t *testing.T) {
	cases := map[string]func(*RoleRoutePreference){
		"both":                 func(r *RoleRoutePreference) { r.FixedAccount = "account-a" },
		"neither":              func(r *RoleRoutePreference) { r.ApprovedPool = nil },
		"duplicate account":    func(r *RoleRoutePreference) { r.ApprovedPool = []AccountID{"a", "a"} },
		"empty account":        func(r *RoleRoutePreference) { r.ApprovedPool = []AccountID{""} },
		"invalid fixed":        func(r *RoleRoutePreference) { r.ApprovedPool = nil; r.FixedAccount = "bad account" },
		"unknown role":         func(r *RoleRoutePreference) { r.Role = "missing" },
		"empty provider":       func(r *RoleRoutePreference) { r.Provider = "" },
		"invalid model":        func(r *RoleRoutePreference) { r.Model = string([]byte{0xff}) },
		"empty policy":         func(r *RoleRoutePreference) { r.Policy.ID = "" },
		"empty revision":       func(r *RoleRoutePreference) { r.Policy.Revision = "" },
		"duplicate capability": func(r *RoleRoutePreference) { r.RequiredCapabilities = []Capability{"x", "x"} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			db, store := openTestStore(t, filepath.Join(t.TempDir(), "reject.sqlite"))
			r := routeFixture()
			change(&r)
			c := PublishCommand{Project: "p", Command: "bad", SchemaVersion: ConfigSchemaVersion, Registry: Registry{Roles: DefaultRoles()}, Routes: []RoleRoutePreference{r}}
			if _, err := store.Publish(context.Background(), c); err == nil {
				t.Fatal("accepted invalid route")
			}
			for _, table := range []string{"crew_revisions", "crew_receipts"} {
				var count int
				if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
					t.Fatalf("partial write %s: %d %v", table, count, err)
				}
			}
		})
	}
}

func TestRouteCanonicalAndValidation(t *testing.T) {
	r := routeFixture()
	registry := Registry{Roles: DefaultRoles()}
	if err := ValidateRoutePreferences([]RoleRoutePreference{r, r}, registry); err == nil {
		t.Fatal("duplicate role accepted")
	}
	before := routeFixture()
	canonical := canonicalRoutes([]RoleRoutePreference{r})
	if !reflect.DeepEqual(r, before) {
		t.Fatal("input mutated")
	}
	canonical[0].ApprovedPool[0] = "changed"
	canonical[0].RequiredCapabilities[0] = "changed"
	if !reflect.DeepEqual(r, before) {
		t.Fatal("slice alias")
	}
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion, Registry: registry}
	_, digest, payload, err := preparePublish(c)
	if err != nil {
		t.Fatal(err)
	}
	c.Routes = []RoleRoutePreference{}
	_, emptyDigest, emptyPayload, err := preparePublish(c)
	if err != nil || digest != emptyDigest || payload != emptyPayload {
		t.Fatal("empty route compatibility")
	}
}
