package crew

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"

	_ "modernc.org/sqlite"
)

func openTestStore(t *testing.T, path string) (*sql.DB, *Store) {
	t.Helper()
	p := filepath.ToSlash(path)
	if v := filepath.VolumeName(path); len(v) == 2 && v[1] == ':' {
		p = "/" + p
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p}).String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := OpenStore(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func TestStoreReopenAndReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "crew #%.sqlite")
	db, s := openTestStore(t, path)
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: 1, Registry: Registry{Roles: DefaultRoles()}}
	first, err := s.Publish(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Entity and capability order do not change the canonical payload.
	c.Registry.Roles[0], c.Registry.Roles[2] = c.Registry.Roles[2], c.Registry.Roles[0]
	caps := c.Registry.Roles[0].RequiredCapabilities
	caps[0], caps[1] = caps[1], caps[0]
	replay, err := s.Publish(ctx, c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	c.Command, c.ExpectedRevision = "two", 1
	c.Registry = Registry{}
	second, err := s.Publish(ctx, c)
	if err != nil || second.Revision != 2 {
		t.Fatalf("second: %+v %v", second, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openTestStore(t, path)
	old, err := s.Query(ctx, "p", 1)
	if err != nil || !reflect.DeepEqual(first, old) {
		t.Fatalf("history: %+v %v", old, err)
	}
	if _, err := s.Query(ctx, "other", 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Registry = Registry{Roles: DefaultRoles()}
	if _, err := s.Publish(ctx, c); !errors.Is(err, ErrCommandConflict) {
		t.Fatalf("conflict: %v", err)
	}
}

func TestStoreRollbackAndRejection(t *testing.T) {
	ctx := context.Background()
	db, s := openTestStore(t, filepath.Join(t.TempDir(), "crew.sqlite"))
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: 1}
	if _, err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	// Fail after the revision INSERT, at the receipt write.
	if _, err := db.Exec(`CREATE TRIGGER fail_receipt BEFORE INSERT ON crew_receipts BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	c.Command, c.ExpectedRevision = "two", 1
	if _, err := s.Publish(ctx, c); err == nil {
		t.Fatal("expected rollback")
	}
	if _, err := s.Query(ctx, "p", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Query(ctx, "p", 2); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("partial revision: %v", err)
	}
	if _, err := db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	c.SchemaVersion = 2
	if _, err := s.Publish(ctx, c); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatal(err)
	}
	c.SchemaVersion = 1
	c.ExpectedRevision = 0
	if _, err := s.Publish(ctx, c); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	c.ExpectedRevision = 1
	if _, err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestStoreRejectsFutureDatabaseSchema(t *testing.T) {
	ctx := context.Background()
	db, s := openTestStore(t, filepath.Join(t.TempDir(), "future.sqlite"))
	c := PublishCommand{Project: "p", Command: "one", SchemaVersion: 1}
	if _, err := s.Publish(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE crew_schema SET version=2"); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(ctx, db); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, c); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatal(err)
	}
	if _, err := s.Query(ctx, "p", 1); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM crew_revisions").Scan(&count); err != nil || count != 1 {
		t.Fatalf("count %d: %v", count, err)
	}
}
