package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreOpen(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"OpenIsIdempotent", checkOpenIsIdempotent},
		{"OpenNoBackfill", checkOpenNoBackfill},
		{"UserVersion", checkOpenUserVersion},
		{"OpenExecutionRow", checkOpenExecutionRow},
		{"OpenPragmas", checkOpenPragmas},
		{"EventsKindIndex", checkOpenEventsKindIndex},
		{"IndexStats", checkOpenIndexStats},
		{"IndexStatsReuse", checkOpenIndexStatsReuse},
		{"IndexStatsLimited", checkOpenIndexStatsLimited},
		{"IndexStatsAtomic", checkOpenIndexStatsAtomic},
		{"SchemaCanonical", checkOpenSchemaCanonical},
		{"RemovedSchemaArtifacts", checkRemovedSchemaArtifacts},
		{"PublicationColumns", checkPublicationColumns},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkOpenUserVersion(t *testing.T) {
	for _, tc := range []struct {
		name, setup string
		version     int
		reject      bool
	}{
		{"empty", "PRAGMA user_version=0", 0, false},
		{"unversioned tables", "CREATE TABLE kept(value TEXT); INSERT INTO kept VALUES('original')", 0, true},
		{"previous", "PRAGMA user_version=4", 4, true},
		{"unsupported", fmt.Sprintf("PRAGMA user_version=%d", schemaVersion+1), schemaVersion + 1, true},
		{"current", schema + "UPDATE run_control SET command_generation=7 WHERE id=1", schemaVersion, false},
	} {
		t.Run(tc.name, func(t *testing.T) { checkOpenVersionCase(t, tc.setup, tc.version, tc.reject) })
	}
}

func checkOpenVersionCase(t *testing.T, setup string, initialVersion int, reject bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "version.sqlite3")
	db, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	defer db.Close()
	_, err = db.Exec(setup)
	designError(t, err, nil)
	var before int
	designError(t, db.QueryRow("PRAGMA schema_version").Scan(&before), nil)
	s, err := Open(path)
	if reject {
		if s != nil {
			s.Close()
		}
		assertSchemaVersionMismatch(t, err, initialVersion)
		var version, after int
		if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != initialVersion {
			t.Fatal(version, err)
		}
		if err := db.QueryRow("PRAGMA schema_version").Scan(&after); err != nil || after != before {
			t.Fatal("rejected database schema changed", before, after, err)
		}
		if initialVersion == 0 {
			var value string
			if err := db.QueryRow("SELECT value FROM kept").Scan(&value); err != nil || value != "original" {
				t.Fatal(value, err)
			}
		}
		return
	}
	designError(t, err, nil)
	defer s.Close()
	assertCanonicalSeeds(t, s.db)
	var generation int
	want := 0
	if initialVersion == schemaVersion {
		want = 7
	}
	if err := s.db.QueryRow("SELECT command_generation FROM run_control WHERE id=1").Scan(&generation); err != nil || generation != want {
		t.Fatal(generation, err)
	}
}

func assertSchemaVersionMismatch(t *testing.T, err error, version int) {
	t.Helper()
	if err == nil {
		t.Fatal("unsupported database accepted")
	}
	for _, want := range []string{"DB schema version mismatch", fmt.Sprintf("user_version=%d (expected %d)", version, schemaVersion), "백업", "업그레이드"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("version mismatch error %q missing %q", err, want)
		}
	}
}

func checkOpenExecutionRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM run_control"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			opened, err := Open(path)
			if err == nil {
				err = opened.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	s, err = OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	var count, auto, generation int
	if err := s.db.QueryRow("SELECT COUNT(*),COALESCE(MAX(auto_start),-1),COALESCE(MAX(command_generation),-1) FROM run_control").Scan(&count, &auto, &generation); err != nil || count != 1 || auto != 0 || generation != 0 {
		t.Fatal(count, auto, generation, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	checkOpenExecutionRowValues(t, s, path)
}

func checkOpenExecutionRowValues(t *testing.T, s *Store, path string) {
	if _, err := s.db.Exec("UPDATE run_control SET auto_start=1,command_generation=7"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var auto, generation int
	if err := s.db.QueryRow("SELECT auto_start,command_generation FROM run_control").Scan(&auto, &generation); err != nil || auto != 1 || generation != 7 {
		t.Fatal(auto, generation, err)
	}
}

func checkOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested # & +", "core.sqlite3")
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		err = s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&count)
		if closeErr := s.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || count != 22 {
			t.Fatalf("tables = %d, %v; want 22", count, err)
		}
	}
}

// §16 Store Open: a second Open only applies the schema, so stored rows cannot change.
func checkOpenNoBackfill(t *testing.T) {
	for _, scale := range []struct {
		name          string
		tasks, events int
	}{
		{"tasks_10", 10, 10},
		{"tasks_100", 100, 1000},
	} {
		t.Run(scale.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			seedOpenRows(t, s, scale.tasks, scale.events)
			before := openTableSnapshot(t, s.db)
			var tasks, events int
			if err := s.db.QueryRow("SELECT (SELECT COUNT(*) FROM tasks),(SELECT COUNT(*) FROM events)").Scan(&tasks, &events); err != nil || tasks <= scale.tasks || events != scale.events {
				t.Fatalf("fixture rows = %d tasks/%d events, %v; want more than %d tasks and %d events", tasks, events, err, scale.tasks, scale.events)
			}
			// The snapshot must really hold the seeded rows, or a missing table would pass by agreement.
			if len(before["tasks"]) != tasks || len(before["events"]) != events {
				t.Fatalf("snapshot rows = %d tasks/%d events; want %d/%d", len(before["tasks"]), len(before["events"]), tasks, events)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if after := openTableSnapshot(t, s.db); !reflect.DeepEqual(before, after) {
				t.Fatalf("Open rewrote stored rows:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

func seedOpenRows(t *testing.T, s *Store, count, events int) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tasks := make([]graph.Task, count)
	for i := range tasks {
		tasks[i] = graph.Task{Title: "task", Spec: "spec", Status: graph.Pending}
	}
	created, assigned, err := s.RegisterGoal(ctx, graph.Goal{Title: "goal", Spec: "spec"}, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	runs := make([]int64, count)
	for i := range runs {
		id, err := s.StartRun(ctx, Run{GoalID: created.ID, TaskID: assigned[i].ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		runs[i] = id
	}
	for i := range events {
		if err := s.AppendEvent(ctx, runs[i%len(runs)], "note", `{"seed":true}`, at); err != nil {
			t.Fatal(err)
		}
	}
}

// Open's bounded optimize runs ANALYZE, which only refreshes SQLite's own statistics tables
// (stat1 and stat4); every table the process owns keeps its rows.
func openTableSnapshot(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT IN ('sqlite_stat1','sqlite_stat4') ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	snapshot := make(map[string][]string, len(tables))
	for _, table := range tables {
		snapshot[table] = openTableRows(t, db, table)
	}
	return snapshot
}

func openTableRows(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query("SELECT * FROM " + table + " ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(data))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	return out
}

func checkOpenEventsKindIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	definition := strings.Replace(schema, "CREATE INDEX IF NOT EXISTS events_kind ON events(kind);", "", 1)
	s := runsStoreWithDefinition(t, path, definition)
	ref := addTasks(t, s)
	id := actionRun(t, s, ref, "implement", "")
	ctx := context.Background()
	if err := s.AppendEvent(ctx, id, "note", `{"kept":true}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	before, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='events_kind'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("fixture index count = %d, %v; want 0", count, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		assertEventsKindIndex(t, s)
		assertOpenIndexStats(t, s)
		after, err := s.Runs(ctx, ref, nil)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("runs changed: %+v, %v", after, err)
		}
		got, err := s.Events(ctx, id)
		if err != nil || !reflect.DeepEqual(events, got) {
			t.Fatalf("events changed: %+v, %v", got, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func checkOpenIndexStats(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprintf("drop_stats=%t", drop), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var count int
			// SQLite can record zero-row statistics for empty partial indexes.
			if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_stat1 s WHERE tbl IN ('runs','events')
			 AND NOT (CAST(stat AS INTEGER)=0 AND EXISTS(SELECT 1 FROM pragma_index_list(s.tbl) i WHERE i.name=s.idx AND i.partial=1))`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("empty tables stats = %d, %v; want 0", count, err)
			}
			ref := addTasks(t, s)
			id := actionRun(t, s, ref, "implement", "")
			if err := s.AppendEvent(context.Background(), id, "note", `{}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if drop {
				// Bypass the writer wrapper so the fixture really has no statistics.
				db, err := sql.Open("sqlite", writerDSN(path))
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec("DROP TABLE sqlite_stat1")
				closeErr := db.Close()
				if err != nil || closeErr != nil {
					t.Fatalf("remove statistics: %v, %v", err, closeErr)
				}
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			assertOpenIndexStats(t, s)
		})
	}
}

func checkOpenIndexStatsReuse(t *testing.T) {
	s, path := newExecutionStore(t)
	insertOpenStats(t, s, 100)
	if _, err := s.db.Exec("ANALYZE quota_observations"); err != nil {
		t.Fatal(err)
	}
	before := readOpenStats(t, s)
	// Change selectivity without changing size: native optimize should reuse the stored statistics.
	if _, err := s.db.Exec("UPDATE quota_observations SET account_key=CAST(seq AS TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := readOpenStats(t, s); after != before {
		t.Fatalf("unchanged size statistics rewritten: %q -> %q", before, after)
	}
	if _, err := s.db.Exec("ANALYZE quota_observations"); err != nil {
		t.Fatal(err)
	}
	if after := readOpenStats(t, s); after == before {
		t.Fatal("fixture must distinguish reused statistics from full analysis", after)
	}
}

func checkOpenIndexStatsLimited(t *testing.T) {
	for _, priorStats := range []bool{false, true} {
		t.Run(fmt.Sprintf("prior_stats=%t", priorStats), func(t *testing.T) {
			s, path := newExecutionStore(t)
			if priorStats {
				insertOpenStats(t, s, 100)
				if _, err := s.db.Exec("ANALYZE quota_observations"); err != nil {
					t.Fatal(err)
				}
				readOpenStats(t, s)
			}
			insertOpenStats(t, s, 100000)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			stat := readOpenStats(t, s)
			var rows, equal int
			if _, err := fmt.Sscan(stat, &rows, &equal); err != nil || rows <= 100 || equal <= 0 || equal >= rows {
				t.Fatalf("expected refreshed, sampled statistics for one account: %q, %v", stat, err)
			}
			var limit int
			if err := s.db.QueryRow("PRAGMA analysis_limit").Scan(&limit); err != nil || limit != 0 {
				t.Fatalf("temporary analysis limit leaked: %d, %v", limit, err)
			}
		})
	}
}

func insertOpenStats(t *testing.T, s *Store, count int) {
	if _, err := s.db.Exec(`WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<?)
	 INSERT INTO quota_observations(account_key,at,kind) SELECT 'same','2026-01-01T00:00:00Z','merge' FROM n`, count); err != nil {
		t.Fatal(err)
	}
}

func readOpenStats(t *testing.T, s *Store) string {
	var stat string
	if err := s.db.QueryRow("SELECT stat FROM sqlite_stat1 WHERE idx='quota_observations_account_at'").Scan(&stat); err != nil {
		t.Fatal(err)
	}
	return stat
}

func assertOpenIndexStats(t *testing.T, s *Store) {
	for _, index := range []string{"events_kind", "events_run_kind", "runs_task"} {
		var count int
		if err := s.db.QueryRow("SELECT count(*) FROM sqlite_stat1 WHERE idx=?", index).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s stats = %d, %v; want 1", index, count, err)
		}
	}
}

func checkOpenIndexStatsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addTasks(t, s)
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, commit := range []bool{false, true} {
		tx, err := s.db.BeginTx(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(context.Background(), "CREATE INDEX goals_title_stats ON goals(title)"); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM sqlite_stat1 WHERE idx='goals_title_stats'").Scan(&count); err != nil || count != 1 {
			t.Fatalf("transaction stats = %d, %v; want 1", count, err)
		}
		assertOpenTitleStats(t, reader, 0)
		want := 0
		if commit {
			err = tx.Commit()
			want = 1
		} else {
			err = tx.Rollback()
		}
		if err != nil {
			t.Fatal(err)
		}
		assertOpenTitleStats(t, reader, want)
	}
}

func assertOpenTitleStats(t *testing.T, s *Store, want int) {
	for _, query := range []string{
		"SELECT count(*) FROM sqlite_master WHERE name='goals_title_stats'",
		"SELECT count(*) FROM sqlite_stat1 WHERE idx='goals_title_stats'",
	} {
		var count int
		if err := s.db.QueryRow(query).Scan(&count); err != nil || count != want {
			t.Fatalf("%s = %d, %v; want %d", query, count, err, want)
		}
	}
}

func assertEventsKindIndex(t *testing.T, s *Store) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND tbl_name='events' AND name='events_kind'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("index count = %d, %v; want 1", count, err)
	}
	var columns string
	if err := s.db.QueryRow("SELECT group_concat(name) FROM pragma_index_info('events_kind')").Scan(&columns); err != nil || columns != "kind" {
		t.Fatalf("index columns = %q, %v; want kind", columns, err)
	}
}

func checkOpenPragmas(t *testing.T) {
	s := newStore(t)
	if s.db.Stats().MaxOpenConnections != 1 {
		t.Fatal("connection limit is not one")
	}
	// Replacement connections must get the pragmas, not only the connection that applied the schema.
	s.db.SetMaxIdleConns(0)
	for name, want := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000"} {
		var got any
		if err := s.db.QueryRow("PRAGMA " + name).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != want {
			t.Fatalf("%s = %v; want %s", name, got, want)
		}
	}
}
