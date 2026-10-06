package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusIndexesExistAfterOpen(t *testing.T) {
	for _, state := range []string{"new", "without-indexes", "before-maestro"} {
		t.Run(state, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			if state != "new" {
				createUnindexedStore(t, path, state == "before-maestro")
			}
			for range 2 {
				s, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { s.Close() })
				checkStatusIndexes(t, s)
				checkMaestroQueryPlan(t, s)
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func createUnindexedStore(t *testing.T, path string, beforeMaestro bool) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Only the table definitions, as shipped before the status indexes.
	definition, _, _ := strings.Cut(schema, "\nCREATE INDEX")
	if beforeMaestro {
		definition = strings.Replace(definition, ",'maestro'", "", 1)
	}
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name IN ('runs_task','events_run_kind')").Scan(&count); err != nil || count != 0 {
		t.Fatalf("fixture has status indexes: count=%d err=%v", count, err)
	}
}

func checkStatusIndexes(t *testing.T, s *Store) {
	for _, index := range []struct{ name, table, columns string }{
		{"runs_task", "runs", "goal_id,task_id"},
		{"events_run_kind", "events", "run_id,kind"},
	} {
		var table, columns string
		if err := s.db.QueryRow("SELECT tbl_name FROM sqlite_master WHERE type='index' AND name=?", index.name).Scan(&table); err != nil || table != index.table {
			t.Fatalf("index %s: table=%q err=%v", index.name, table, err)
		}
		if err := s.db.QueryRow("SELECT group_concat(name,',') FROM (SELECT name FROM pragma_index_info(?) ORDER BY seqno)", index.name).Scan(&columns); err != nil || columns != index.columns {
			t.Fatalf("index %s: columns=%q err=%v", index.name, columns, err)
		}
	}
}

func checkMaestroQueryPlan(t *testing.T, s *Store) {
	// Keep this SELECT identical to MaestroNotices, including both events accesses.
	const query = `SELECT t.goal_id,t.id,CASE WHEN r.status='succeeded' THEN COALESCE(r.result,'') ELSE '' END,
		COALESCE((SELECT MAX(e.seq) FROM events e JOIN runs n ON n.id=e.run_id
		 WHERE n.goal_id=t.goal_id AND n.task_id=t.id AND e.kind='note'
		 AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload,'$.maestro') END='limit reached'),0)
		> COALESCE((SELECT MAX(seq) FROM events WHERE run_id=r.id),0)
		FROM tasks t LEFT JOIN runs r ON r.id=(SELECT MAX(id) FROM runs
		 WHERE goal_id=t.goal_id AND task_id=t.id AND stage='maestro')
		WHERE (?='' OR t.goal_id=?) ORDER BY t.goal_id,t.id`
	if _, err := s.db.Exec("PRAGMA automatic_index=OFF"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.Query("EXPLAIN QUERY PLAN "+query, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details []string
	var eventSearches int
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
		if strings.HasPrefix(detail, "SCAN e") {
			t.Errorf("events table scan: %s", detail)
		}
		if strings.HasPrefix(detail, "SEARCH ") && strings.Contains(detail, "events_run_kind") {
			eventSearches++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if eventSearches != 2 {
		t.Fatalf("want two indexed events searches, got %d: %v", eventSearches, details)
	}
}
