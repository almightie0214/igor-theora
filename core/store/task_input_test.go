package store

import (
	"context"
	"database/sql"
	"github.com/almightie0214/igor-theora/core/graph"
	"strings"
	"testing"
)

func TestTaskInputStorage(t *testing.T) {
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"before run and constraints", checkTaskInputBeforeRun},
		{"trigger rollback", checkTaskInputTriggerFailure},
		{"human wait storage", checkTaskInputWait},
	} {
		t.Run(row.name, row.check)
	}
}

func checkTaskInputBeforeRun(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	const insert = `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at) VALUES('G-1',? ,?,'first','2026-01-01T00:00:00Z')`
	for _, row := range []struct {
		task, kind string
		valid      bool
	}{{"T-1", "tell", true}, {"missing", "tell", false}, {"T-1", "bad", false}} {
		_, err := s.db.Exec(insert, row.task, row.kind)
		if (err == nil) != row.valid {
			t.Fatalf("%+v: %v", row, err)
		}
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE source_run IS NULL AND source_turn IS NULL`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM runs`, 0)
}

func inputEvent(t *testing.T, db *sql.DB, run int64, body string) int64 {
	s := &Store{db: db}
	var ref graph.TaskRef
	if err := db.QueryRow(runTaskSQL("?"), run).Scan(&ref.GoalID, &ref.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Tell(context.Background(), ref, body, "human"); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.QueryRow(`SELECT MAX(id) FROM task_inputs`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func inputCount(t *testing.T, db *sql.DB, query string, want int64) {
	var got int64
	if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
		t.Fatalf("%s: %d, %v; want %d", query, got, err, want)
	}
}

func checkTaskInputTriggerFailure(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	run := actionRun(t, s, ref, "implement", "")
	before := goalUpdateSnapshot(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_input BEFORE INSERT ON task_inputs BEGIN SELECT RAISE(ABORT,'input failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Tell(context.Background(), ref, "fail", "human"); err == nil || !strings.Contains(err.Error(), "input failure") {
		t.Fatal(err)
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("failed link left an event or changed task")
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	if _, err := s.db.Exec(`DROP TRIGGER reject_input`); err != nil {
		t.Fatal(err)
	}
	inputEvent(t, s.db, run, "success")
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 1)
}
