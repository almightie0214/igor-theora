package flow

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func fileDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	p := filepath.ToSlash(path)
	if v := filepath.VolumeName(path); len(v) == 2 && v[1] == ':' {
		p = "/" + p
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p}).String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func storePath(t *testing.T) string {
	t.Helper()
	base := os.Getenv("TMP")
	dir, err := os.MkdirTemp(base, "flow-store-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "flow #%.sqlite")
}

func TestStoreInitializeReopen(t *testing.T) {
	ctx := context.Background()
	path := storePath(t)
	db := fileDatabase(t, path)
	if _, err := db.Exec("PRAGMA user_version = 71"); err != nil {
		t.Fatal(err)
	}
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO flow_goals(project,id,goal_key,objective,state) VALUES('p','g','key','objective','active')")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = fileDatabase(t, path)
	if _, err := newStore(ctx, db); err != nil {
		t.Fatal(err)
	}
	var objective string
	if err := db.QueryRow("SELECT objective FROM flow_goals WHERE project='p' AND id='g'").Scan(&objective); err != nil || objective != "objective" {
		t.Fatalf("reopen: %q %v", objective, err)
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 71 {
		t.Fatalf("shared version changed: %d %v", version, err)
	}

}

func TestStorePhysicalSchemaAndRollback(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("injected transaction failure")
	err = s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO flow_goals(project,id,goal_key,objective,state) VALUES('p','g','k','o','active')"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO flow_events(project,entity_id,command_id,evidence) VALUES('p','g','c',x'01')"); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO flow_receipts VALUES('p','c',zeroblob(32),x'01')"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	for _, table := range []string{"flow_goals", "flow_events", "flow_receipts"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial write %s: %d %v", table, count, err)
		}
	}
	if _, err := db.Exec("ALTER TABLE flow_goals ADD COLUMN unexpected TEXT"); err != nil {
		t.Fatal(err)
	}
	if _, err := newStore(ctx, db); !errors.Is(err, errInvalidSchema) {
		t.Fatalf("changed schema: %v", err)
	}
	var columns int
	if err := db.QueryRow("SELECT count(*) FROM pragma_table_info('flow_goals') WHERE name='unexpected'").Scan(&columns); err != nil || columns != 1 {
		t.Fatalf("storage changed during validation: %d %v", columns, err)
	}

}

func TestStoreHasNoExternalCallLifecycleTables(t *testing.T) {
	db := fileDatabase(t, storePath(t))
	if _, err := newStore(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name LIKE 'flow_call_%'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("Flow still owns %d external-call lifecycle tables", count)
	}
}

func TestStoreConnectionConstraints(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	s, err := newStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// Hold each checkout to force distinct physical pooled connections.
	for range 3 {
		conn, err := s.connection(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var enabled int
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
			t.Fatalf("foreign keys: %d %v", enabled, err)
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO flow_tasks(project,id,goal_id,task_key,objective,state) VALUES('p','t','missing','k','o','pending')"); err == nil {
			t.Fatal("dangling goal accepted")
		}
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO flow_goals(project,id,goal_key,objective,state) VALUES('p','g','k','o','active'),('p','g2','k','o','active')")
		return err
	})
	if err == nil {
		t.Fatal("duplicate key accepted")
	}
	// A fresh physical connection must also be configured after pool eviction.
	db.SetMaxIdleConns(0)
	if err := s.write(ctx, func(tx *sql.Tx) error {
		var enabled int
		if err := tx.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil {
			return err
		}
		if enabled != 1 {
			return errors.New("replacement connection lacks foreign keys")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
