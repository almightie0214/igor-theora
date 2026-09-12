package crew

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestRouteWithoutReserveRevisionReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "route.sqlite")
	db, store := openTestStore(t, path)
	r := routeFixture()
	r.Protocol, r.Effort = "codex-oauth", "low"

	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion, Registry: Registry{Roles: DefaultRoles()}, Routes: []RoleRoutePreference{r}}
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Routes[0].Effort = "high"
	if _, err = store.Publish(ctx, c); !errors.Is(err, ErrCommandConflict) {
		t.Fatal("changed route replay accepted", err)
	}
	c.Command, c.ExpectedRevision = "two", 1
	second, err := store.Publish(ctx, c)
	if err != nil || second.Digest == first.Digest {
		t.Fatal("route not in immutable digest", err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openTestStore(t, path)
	old, err := reopened.Query(ctx, "p", 1)
	if err != nil || old.Routes[0].Effort != "low" {
		t.Fatal("old route lost", err)
	}
}

func TestRouteUnknownStoredFieldsAreNotRewritten(t *testing.T) {
	for _, field := range []string{"FixedAccount", "ApprovedPool", "CatalogRevisions"} {
		t.Run(field, func(t *testing.T) { assertUnknownRouteFieldRetained(t, field) })
	}
}

func assertUnknownRouteFieldRetained(t *testing.T, field string) {
	t.Helper()
	ctx := context.Background()
	db, store := openTestStore(t, filepath.Join(t.TempDir(), "unknown.sqlite"))
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion, Registry: Registry{Roles: DefaultRoles()}, Routes: []RoleRoutePreference{routeFixture()}}
	if _, err := store.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := db.QueryRow("SELECT content FROM crew_revisions WHERE project='p' AND revision=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var content map[string]json.RawMessage
	if err := json.Unmarshal(raw, &content); err != nil {
		t.Fatal(err)
	}
	var routes []map[string]json.RawMessage
	if err := json.Unmarshal(content["Routes"], &routes); err != nil {
		t.Fatal(err)
	}
	routes[0][field] = json.RawMessage(`null`)
	content["Routes"], _ = json.Marshal(routes)
	raw, _ = json.Marshal(content)
	digest := sha256.Sum256(raw)
	if _, err := db.Exec("UPDATE crew_revisions SET content=?,digest=? WHERE project='p' AND revision=1", raw, digest[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Query(ctx, "p", 1); err == nil {
		t.Fatal("unknown stored policy accepted")
	}
	var after []byte
	if err := db.QueryRow("SELECT content FROM crew_revisions WHERE project='p' AND revision=1").Scan(&after); err != nil || !bytes.Equal(raw, after) {
		t.Fatal("stored evidence rewritten", err)
	}
}
