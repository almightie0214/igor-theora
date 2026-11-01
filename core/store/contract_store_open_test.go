package store

import (
	"context"
	"database/sql"

	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStoreOpen(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"OpenIsIdempotent", checkOpenIsIdempotent},
		{"OpenExecutionRow", checkOpenExecutionRow},
		{"OpenOldControl", checkOpenOldControl},
		{"OpenOldControlFailure", checkOpenOldControlFailure},
		{"OpenWithoutOldControlColumns", checkOpenWithoutOldControlColumns},
		{"OpenPragmas", checkOpenPragmas},
		{"EventsKindIndex", checkOpenEventsKindIndex},
		{"IndexStats", checkOpenIndexStats},
		{"IndexStatsReuse", checkOpenIndexStatsReuse},
		{"IndexStatsLimited", checkOpenIndexStatsLimited},
		{"IndexStatsAtomic", checkOpenIndexStatsAtomic},
		{"GoalDefectColumn", checkOpenDefectColumn},
		{"RelatedGoals", checkOpenRelatedGoals},
		{"TaskChecks", checkOpenTaskChecks},
		{"RunsRebuildKeepsRows", checkRunsRebuildKeepsRows},
		{"RunsRebuildWithTriggers", checkRunsRebuildWithTriggers},
		{"RunsRebuildFailureLeavesOriginal", checkRunsRebuildFailureLeavesOriginal},
		{"RunsRebuildConcurrentOpen", checkRunsRebuildConcurrentOpen},
		{"SchemaCanonical", checkOpenSchemaCanonical},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func assertControlColumns(t *testing.T, s *Store, want string) {
	var got string
	if err := s.db.QueryRow("SELECT group_concat(name, ',') FROM pragma_table_info('run_control')").Scan(&got); err != nil || got != want {
		t.Fatalf("control columns=%q, want %q: %v", got, want, err)
	}
}

func checkOpenOldControl(t *testing.T) {
	for _, row := range []bool{true, false} {
		t.Run(fmt.Sprintf("row=%t", row), func(t *testing.T) {
			s, path := newExecutionStore(t)
			seedOldControl(t, s, row)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			start, results := make(chan struct{}), make(chan error, 2)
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
			opened, err := OpenReadOnly(path)
			if err != nil {
				t.Fatal(err)
			}
			assertControlColumns(t, opened, "id,auto_start,command_generation,attempt_choices_active,task_inputs_active")
			var count, auto, generation int
			err = opened.db.QueryRow("SELECT COUNT(*),MAX(auto_start),MAX(command_generation) FROM run_control").Scan(&count, &auto, &generation)
			wantAuto, wantGeneration := 0, 0
			if row {
				wantAuto, wantGeneration = 1, 7
			}
			if err != nil || count != 1 || auto != wantAuto || generation != wantGeneration {
				t.Fatal(count, auto, generation, err)
			}
			if err := opened.Close(); err != nil {
				t.Fatal(err)
			}
			checkReaddedControlColumn(t, path, wantAuto, wantGeneration)
		})
	}
}

func checkReaddedControlColumn(t *testing.T, path string, wantAuto, wantGeneration int) {
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("ALTER TABLE run_control ADD COLUMN execution_contract INTEGER NOT NULL DEFAULT 0"); err != nil {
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
	assertControlColumns(t, s, "id,auto_start,command_generation,attempt_choices_active,task_inputs_active")
	var auto, generation int
	if err := s.db.QueryRow("SELECT auto_start,command_generation FROM run_control").Scan(&auto, &generation); err != nil || auto != wantAuto || generation != wantGeneration {
		t.Fatal(auto, generation, err)
	}
}

func checkOpenOldControlFailure(t *testing.T) {
	s, path := newExecutionStore(t)
	seedOldControl(t, s, true)
	if _, err := s.db.Exec(`CREATE TRIGGER control_guard AFTER UPDATE ON run_control BEGIN SELECT NEW.execution_contract; END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err == nil {
		opened.Close()
		t.Fatal("open accepted a column referenced by a trigger")
	}
	if !strings.Contains(err.Error(), "execution_contract") {
		t.Fatalf("unexpected open error: %v", err)
	}
	reader, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	assertControlColumns(t, reader, "id,mode,target,execution_contract,auto_start,command_generation,attempt_choices_active,task_inputs_active")
	var mode, target string
	var contract, auto, generation int
	if err := reader.db.QueryRow("SELECT mode,target,execution_contract,auto_start,command_generation FROM run_control").Scan(&mode, &target, &contract, &auto, &generation); err != nil || mode != "running" || target != "g/a" || contract != 1 || auto != 1 || generation != 7 {
		t.Fatal(mode, target, contract, auto, generation, err)
	}
}

func checkOpenWithoutOldControlColumns(t *testing.T) {
	s, path := newExecutionStore(t)
	addExecutionGoal(t, s, "g", "a")
	assertControlColumns(t, s, "id,auto_start,command_generation,attempt_choices_active,task_inputs_active")
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var count int
	if err := other.db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('run_control') WHERE name IN ('mode','target','execution_contract')").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	generation := executionCommand(t, other, 0, "task", "start", "g/a")
	checkExecutionSelected(t, other, "g", "a", true, generation)
	generation, err = other.ResetExecution(context.Background())
	if err != nil || generation != 2 {
		t.Fatal(generation, err)
	}
	checkExecutionSelected(t, other, "g", "a", false, generation)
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
		if err != nil || count != 17 {
			t.Fatalf("tables = %d, %v; want 17", count, err)
		}
	}
}

func checkOpenEventsKindIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	definition := strings.Replace(schema, "CREATE INDEX IF NOT EXISTS events_kind ON events(kind);", "", 1)
	s := runsStoreWithDefinition(t, path, "native", definition)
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

func checkOpenDefectColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s != nil {
			s.Close()
		}
	})
	addGoalText(t, s, seqGoal("g", "a"))
	if _, err := s.db.Exec("ALTER TABLE goals DROP COLUMN defect_of"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		goal, err := s.Goal(context.Background(), "g")
		if err != nil || goal.DefectOf != "" || goal.Title != "short" {
			t.Fatalf("old Goal = %+v, %v", goal, err)
		}
		if _, err := s.db.Exec("UPDATE goals SET defect_of=NULL WHERE id='g'"); err == nil {
			t.Fatal("defect_of accepted NULL")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func checkOpenTaskChecks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addGoalText(t, s, seqGoal("g", "a"))
	if _, err := s.db.Exec("ALTER TABLE tasks DROP COLUMN checks"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		assertTaskChecks(t, s, graph.TaskRef{GoalID: "g", ID: "a"}, "[]")
		if _, err := s.db.Exec("UPDATE tasks SET checks=NULL WHERE goal_id='g'"); err == nil {
			t.Fatal("checks accepted NULL")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	assertTaskChecks(t, r, graph.TaskRef{GoalID: "g", ID: "a"}, "[]")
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

func checkRunsRebuildKeepsRows(t *testing.T) {
	for _, cached := range []string{"native", "appended", "absent"} {
		t.Run(cached, func(t *testing.T) { checkRunsRebuild(t, cached, "") })
	}
	for _, stage := range []string{"check", "wiki", "advisor"} {
		t.Run("only "+stage+" absent", func(t *testing.T) { checkRunsRebuild(t, "native", stage) })
	}
}

func checkRunsRebuildFailureLeavesOriginal(t *testing.T) {
	s := oldRunsStore(t, filepath.Join(t.TempDir(), "core.sqlite3"), "native")
	ref := addTasks(t, s)
	id := actionRun(t, s, ref, "implement", "")
	before, err := s.Runs(context.Background(), ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`CREATE VIEW run_snapshot AS SELECT id FROM runs`, "ALTER TABLE runs ADD COLUMN extra TEXT"} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	var trigger string
	if err := s.db.QueryRow("SELECT sql FROM sqlite_master WHERE name='runs_cache_add'").Scan(&trigger); err != nil {
		t.Fatal(err)
	}
	if err := rebuildRuns(s.db); err == nil {
		t.Fatal("accepted an unrecognized source column")
	}
	assertRunObjects(t, s, trigger, len(before))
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

func assertRunObjects(t *testing.T, s *Store, trigger string, count int) {
	var afterTrigger string
	if err := s.db.QueryRow("SELECT sql FROM sqlite_master WHERE name='runs_cache_add'").Scan(&afterTrigger); err != nil || afterTrigger != trigger {
		t.Fatalf("failed rebuild changed trigger: %q %v", afterTrigger, err)
	}
	var visible int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM run_snapshot").Scan(&visible); err != nil || visible != count {
		t.Fatalf("failed rebuild changed view: %d %v", visible, err)
	}
}

func checkRunsRebuildConcurrentOpen(t *testing.T) {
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

func checkRunsRebuildWithTriggers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s != nil {
			s.Close()
		}
	})
	ref := addTasks(t, s)
	seedOldRuns(t, s, ref, "native")
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	payload := `{"Provider":"codex","Model":"fixture","Cache":{"Add":{"input":10,"cached":8}}}`
	if err := s.AppendEvent(ctx, 17, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,result) VALUES(201,'g','a',0,0,'design_review','succeeded','2026-01-01T00:00:00Z','{"revision":3}'),(202,'g','a',0,0,'design_review','succeeded','2026-01-01T00:00:00Z','{"revision":3}')`,
		`INSERT INTO design_drafts(chat_id,id,title,body,revision,registered_run,updated_at) VALUES(1,'draft','Draft','Body',3,201,'2026-01-01T00:00:00Z')`,
		`CREATE VIEW run_snapshot AS SELECT id,cache FROM runs`,
		`CREATE TRIGGER run_progress_note AFTER UPDATE OF progress ON runs BEGIN INSERT INTO events(run_id,at,kind,payload) VALUES(NEW.id,NEW.started_at,'note',json_object('progress',NEW.progress)); END`,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	before, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, 17)
	if err != nil {
		t.Fatal(err)
	}
	// Start with Open's real triggers; change only the CHECK to the preceding schema.
	var version int
	if err := s.db.QueryRow("PRAGMA schema_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`PRAGMA writable_schema=ON;
		UPDATE sqlite_master SET sql=replace(sql,',''check''','') WHERE type='table' AND name='runs';
		PRAGMA writable_schema=OFF; PRAGMA schema_version=` + fmt.Sprint(version+1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	assertRunsRebuilt(t, s, ref, before, events)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Stage: "check", StartedAt: at})
	if err != nil || id <= 202 {
		t.Fatalf("check insert / sequence: %d %v", id, err)
	}
	checkRebuiltRunTriggers(t, s, payload, at)
}

func checkRebuiltRunTriggers(t *testing.T, s *Store, payload string, at time.Time) {
	ctx := context.Background()
	if err := s.AppendEvent(ctx, 17, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
	var input, cached int
	if err := s.db.QueryRow(`SELECT json_extract(cache,'$."codex/fixture".input'),json_extract(cache,'$."codex/fixture".cached') FROM run_snapshot WHERE id=17`).Scan(&input, &cached); err != nil || input != 20 || cached != 16 {
		t.Fatalf("cache or view not retained: input=%d cached=%d %v", input, cached, err)
	}
	if _, err := s.db.Exec("UPDATE design_drafts SET registered_run=202 WHERE id='draft'"); err == nil || !strings.Contains(err.Error(), "design draft revision already registered") {
		t.Fatalf("draft registration trigger lost: %v", err)
	}
	var registered int64
	if err := s.db.QueryRow("SELECT registered_run FROM design_drafts WHERE id='draft'").Scan(&registered); err != nil || registered != 201 {
		t.Fatalf("rejected registration changed draft: %d %v", registered, err)
	}
	if err := s.SetRunProgress(ctx, 21, "ready"); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, 21)
	if err != nil || len(events) != 1 || events[0].Payload != `{"progress":"ready"}` {
		t.Fatalf("run-owned trigger lost: %+v %v", events, err)
	}
}

func oldRunsStore(t *testing.T, path, cached string) *Store {
	definition := strings.Replace(schema, ",'maestro','release'", "", 1)
	definition = strings.Replace(definition, ",'design'", "", 1)
	definition = strings.Replace(definition, ",'check'", "", 1)
	return runsStoreWithDefinition(t, path, cached, definition)
}

func checkRunsRebuild(t *testing.T, cached, onlyStage string) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	var s *Store
	if onlyStage != "" {
		s = runsStoreWithDefinition(t, path, cached, strings.Replace(schema, ",'"+onlyStage+"'", "", 1))
	} else {
		s = oldRunsStore(t, path, cached)
	}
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
	for _, stage := range []string{"maestro", "design", "check", "wiki"} {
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

func seedOldRuns(t *testing.T, s *Store, ref graph.TaskRef, cached string) ([]Run, []Event) {
	ctx := context.Background()
	// Seed by name so the appended-column case also has meaningful data.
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
