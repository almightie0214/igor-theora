package crew

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAccountConnectionsAreExplicitDurableProjectSubsets(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "connections.sqlite")
	db, s := openTestStore(t, path)
	root := Root{store: s}
	for _, id := range []AccountID{"one", "one", "two"} {
		if err := root.ConnectAccount(ctx, "project", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openTestStore(t, path)
	root = Root{store: reopened}
	ids, err := root.ConnectedAccounts(ctx, "project")
	if err != nil || !reflect.DeepEqual(ids, []AccountID{"one", "two"}) {
		t.Fatal(ids, err)
	}
	other, err := root.ConnectedAccounts(ctx, "other")
	if err != nil || len(other) != 0 {
		t.Fatal("cross-project grant", other, err)
	}
}
