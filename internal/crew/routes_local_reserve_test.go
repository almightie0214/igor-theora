package crew

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestRouteLocalReserveRevisionReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reserve.sqlite")
	db, store := openTestStore(t, path)
	r := routeFixture()
	r.Protocol, r.Effort, r.ContextPolicy = "codex-oauth-profile-v2", "low", "codex-serialized-local-reserve-v1"
	r.LocalReserveTokens = 16000
	r.ToolNamePolicy = "codex-function-names-v1"
	r.PrivateContinuationPolicy = "codex-protected-private-v1"
	r.CatalogRevisions = map[AccountID]string{"account-a": "catalog-a", "account-b": "catalog-b"}
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: ConfigSchemaVersion, Registry: Registry{Roles: DefaultRoles()}, Routes: []RoleRoutePreference{r}}
	first, err := store.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Routes[0].PrivateContinuationPolicy = "different-policy"
	if _, err = store.Publish(ctx, c); !errors.Is(err, ErrCommandConflict) {
		t.Fatal("private policy not pinned", err)
	}
	c.Routes[0].PrivateContinuationPolicy = r.PrivateContinuationPolicy
	c.Routes[0].LocalReserveTokens = 8000
	if _, err = store.Publish(ctx, c); !errors.Is(err, ErrCommandConflict) {
		t.Fatal("changed reserve replay accepted", err)
	}
	c.Command, c.ExpectedRevision = "two", 1
	second, err := store.Publish(ctx, c)
	if err != nil || second.Digest == first.Digest {
		t.Fatal("reserve not in immutable digest", err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openTestStore(t, path)
	old, err := reopened.Query(ctx, "p", 1)
	if err != nil || old.Routes[0].LocalReserveTokens != 16000 || old.Routes[0].ToolNamePolicy != r.ToolNamePolicy || old.Routes[0].PrivateContinuationPolicy != r.PrivateContinuationPolicy {
		t.Fatal("old reserve lost", err)
	}
}
