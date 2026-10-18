package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func compareAt(minutes int) time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
}

func compareDB(t *testing.T, dir string) *sql.DB {
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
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

func compareEqual(t *testing.T, got, want any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}
}

func compareSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func consoleCompareFixture(t *testing.T, id string, sources ...string) (string, *store.Store, *sql.DB) {
	dir, s, cfg := compareFixture(t)
	data := comparePlanJSON(id, "a", "b")
	if len(sources) > 0 {
		var plan comparePlan
		if err := json.Unmarshal(data, &plan); err != nil {
			t.Fatal(err)
		}
		plan.Tasks = sources
		var err error
		data, err = json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
	}
	if code, err := compareRegister(context.Background(), s, data, cfg, io.Discard); code != 0 || err != nil {
		t.Fatalf("register: %d %v", code, err)
	}
	db := compareDB(t, dir)
	compareSQL(t, db, "UPDATE goals SET created_at=? WHERE id=?", compareAt(0).Format(time.RFC3339), "theora-compare-"+id)
	compareSQL(t, db, "UPDATE tasks SET status='pending',attempt=0 WHERE goal_id=?", "theora-compare-"+id)
	return dir, s, db
}
