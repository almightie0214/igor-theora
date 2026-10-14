package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func oldRunsStore(t *testing.T, path, cached string) *Store {
	definition := strings.Replace(schema, ",'maestro','release'", "", 1)
	definition = strings.Replace(definition, ",'design'", "", 1)
	return runsStoreWithDefinition(t, path, cached, definition)
}

func runsStoreWithDefinition(t *testing.T, path, cached, definition string) *Store {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000"); err != nil {
		t.Fatal(err)
	}
	if cached != "native" {
		definition = strings.Replace(definition, "  cached_input_tokens INTEGER NOT NULL DEFAULT 0,\n", "", 1)
	}
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	// These fixtures bypass Open but seed tasks through the current AddGoal API.
	if _, err := db.Exec("ALTER TABLE tasks ADD COLUMN brief TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatal(err)
	}
	if cached == "appended" {
		if err := addCachedColumn(db); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{db: db}
}

func TestStoreRunProgressRebuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	s := oldRunsStore(t, path, "native")
	ref := addTasks(t, s)
	at := time.Date(2026, 10, 12, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "gate", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	progress := `{"step":2,"done":1,"next":"./b"}`
	if err := s.SetRunProgress(context.Background(), id, progress); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	run, err := s.LastRun(context.Background(), ref, "gate")
	if err != nil || run.ID != id || run.Progress != progress {
		t.Fatalf("rebuilt=%+v err=%v", run, err)
	}
	present, err := runsHaveStages(context.Background(), s.db)
	if err != nil || !present {
		t.Fatalf("stages=%v err=%v", present, err)
	}
}

func TestRunsRebuildKeepsModelBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	definition := strings.Replace(schema, ",'maestro','release'", "", 1)
	definition = strings.Replace(definition, "  model TEXT NOT NULL DEFAULT '',\n", "", 1)
	s := runsStoreWithDefinition(t, path, "native", definition)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, id, "model_response", `{"Provider":"codex","Model":"gpt-6-luna"}`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE runs SET status='succeeded',finished_at=? WHERE id=?", timestamp(at), id); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	present, err := runsHaveStages(ctx, s.db)
	if err != nil || !present {
		t.Fatalf("stages=%v err=%v", present, err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 1 || runs[0].ID != id || runs[0].Model != "codex/gpt-6-luna" {
		t.Fatalf("rebuilt runs=%+v err=%v", runs, err)
	}
}

func TestRunsRebuildKeepsRows(t *testing.T) {
	for _, cached := range []string{"native", "appended", "absent"} {
		t.Run(cached, func(t *testing.T) { checkRunsRebuild(t, cached) })
	}
}

func checkRunsRebuild(t *testing.T, cached string) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s := oldRunsStore(t, path, cached)
	ref := addTasks(t, s)
	before, events := seedOldRuns(t, s, ref, cached)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	assertRunsRebuilt(t, s, ref, before, events)
	for _, stage := range []string{"maestro", "design"} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: stage, StartedAt: at})
		if err != nil || id <= 200 {
			t.Fatalf("%s insert / sequence: %d %v", stage, id, err)
		}
	}
	var version int
	if err := s.db.QueryRow("PRAGMA schema_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var secondVersion int
	if err := s.db.QueryRow("PRAGMA schema_version").Scan(&secondVersion); err != nil || version != secondVersion {
		t.Fatalf("second open rebuilt schema: %d -> %d, %v", version, secondVersion, err)
	}
}

func seedOldRuns(t *testing.T, s *Store, ref graph.TaskRef, cached string) ([]Run, []Event) {
	ctx := context.Background()
	// Seed by name so the pre-§16.2 case also has meaningful data.
	statements := []string{
		`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,failure,started_at,finished_at,worktree,base_commit,candidate_commit,merged_commit,input_tokens,output_tokens,result)
		 VALUES(17,'g','a',2,3,'implement','failed','gate_failed','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','tree','base','candidate','merged',41,9,'{"summary":"kept"}')`,
		`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at) VALUES(21,'g','a',2,3,'gate','running','2026-01-01T00:00:00Z')`,
		`INSERT INTO events(seq,run_id,at,kind,payload) VALUES(31,17,'2026-01-01T00:00:00Z','note','{"kept":true}')`,
		`CREATE INDEX runs_task_idx ON runs(goal_id,task_id,id DESC)`,
		`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at) VALUES(200,'g','a',2,3,'gate','running','2026-01-01T00:00:00Z')`,
		`DELETE FROM runs WHERE id=200`,
	}
	for _, statement := range statements {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if cached != "absent" {
		if _, err := s.db.Exec("UPDATE runs SET cached_input_tokens=13 WHERE id=17"); err != nil {
			t.Fatal(err)
		}
	}
	if cached == "absent" {
		// Keep the fixture old; the expected Run will receive default zero on Open.
		if err := addCachedColumn(s.db); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cached == "absent" {
		if _, err := s.db.Exec("ALTER TABLE runs DROP COLUMN cached_input_tokens"); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Events(ctx, 17)
	if err != nil {
		t.Fatal(err)
	}
	return before, events
}

func assertRunsRebuilt(t *testing.T, s *Store, ref graph.TaskRef, before []Run, events []Event) {
	ctx := context.Background()
	after, err := s.Runs(ctx, ref, nil)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("runs changed: before=%+v after=%+v err=%v", before, after, err)
	}
	got, err := s.Events(ctx, 17)
	if err != nil || !reflect.DeepEqual(events, got) {
		t.Fatalf("events changed: %+v %v", got, err)
	}
	var count, enabled int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='runs_task_idx'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("index lost: %d %v", count, err)
	}
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("foreign keys not enabled: %d %v", enabled, err)
	}
	rows, err := s.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("foreign key check failed: %v", rows.Err())
	}
	if err := s.AppendEvent(ctx, 999, "note", "{}", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("invalid run reference accepted after rebuild")
	}
}

func TestRunsRebuildFailureLeavesOriginal(t *testing.T) {
	s := oldRunsStore(t, filepath.Join(t.TempDir(), "core.sqlite3"), "native")
	ref := addTasks(t, s)
	id := actionRun(t, s, ref, "implement", "")
	before, err := s.Runs(context.Background(), ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("ALTER TABLE runs ADD COLUMN extra TEXT"); err != nil {
		t.Fatal(err)
	}
	if err := rebuildRuns(s.db); err == nil {
		t.Fatal("accepted an unrecognized source column")
	}
	after, err := s.Runs(context.Background(), ref, nil)
	if err != nil || !reflect.DeepEqual(before, after) || after[0].ID != id {
		t.Fatalf("failed rebuild changed rows: %+v %v", after, err)
	}
	var enabled, count int
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("failed rebuild left foreign keys off: %d %v", enabled, err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='runs_next'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed rebuild left runs_next: %d %v", count, err)
	}
	present, err := runsHaveStages(context.Background(), s.db)
	if err != nil || present {
		t.Fatalf("failed rebuild changed CHECK: %v %v", present, err)
	}
}

func TestRunsRebuildConcurrentOpen(t *testing.T) {
	for iteration := range 10 {
		t.Run(fmt.Sprint(iteration), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s := runsStoreWithDefinition(t, path, "absent", strings.Replace(schema, ",'release'", "", 1))
			addTasks(t, s)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			results := make(chan error, 4)
			for range 4 {
				go func() {
					<-start
					s, err := Open(path)
					if err == nil {
						present, readErr := runsHaveStages(context.Background(), s.db)
						if readErr != nil || !present {
							err = fmt.Errorf("required stage absent: %v", readErr)
						}
						if closeErr := s.Close(); err == nil {
							err = closeErr
						}
					}
					results <- err
				}()
			}
			close(start)
			for range 4 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
		})
	}
}
