package main

import (
	"context"
	"database/sql"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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

func compareRun(t *testing.T, s *store.Store, task, stage string, attempt, round int, base, status string) int64 {
	ctx := context.Background()
	at := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, store.Run{GoalID: "G-1", TaskID: task, Attempt: attempt, Round: round, Stage: stage, BaseCommit: base, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	var failure graph.Failure
	if status == "failed" {
		failure = graph.ProviderUnavailable
	}
	if err := s.FinishRun(ctx, id, status, failure, "", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return id
}
