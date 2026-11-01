package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskInputStorage(t *testing.T) {
	for _, row := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"before run and constraints", checkTaskInputBeforeRun},
		{"trigger rollback", checkTaskInputTriggerFailure},
		{"human wait storage", checkTaskInputWait},
		{"request candidates and first literal", checkTaskInputRequestCandidates},
		{"activation writer serialization", checkTaskInputActivationWriter},
		{"activation position rollback", func(t *testing.T) { checkTaskInputActivationFailure(t, "positions") }},
		{"activation bit rollback", func(t *testing.T) { checkTaskInputActivationFailure(t, "activation") }},
	} {
		t.Run(row.name, row.check)
	}
}

func checkTaskInputBeforeRun(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	if err := s.Tell(context.Background(), ref, "not active yet", "human"); !errors.Is(err, ErrTellNotStarted) {
		t.Fatal(err)
	}
	const insert = `INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at) VALUES('g',? ,?,'first','2026-01-01T00:00:00Z')`
	for _, row := range []struct {
		task, kind string
		valid      bool
	}{{"a", "tell", true}, {"missing", "tell", false}, {"a", "bad", false}} {
		_, err := s.db.Exec(insert, row.task, row.kind)
		if (err == nil) != row.valid {
			t.Fatalf("%+v: %v", row, err)
		}
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs WHERE source_run IS NULL AND source_event IS NULL`, 1)
	inputCount(t, s.db, `SELECT COUNT(*) FROM runs`, 0)
	inputCount(t, s.db, `SELECT task_inputs_active FROM run_control`, 0)
	if _, err := s.db.Exec(`UPDATE run_control SET task_inputs_active=2`); err == nil {
		t.Fatal("invalid activation accepted")
	}
}

func inputEvent(t *testing.T, db *sql.DB, run int64, body string) int64 {
	data, err := json.Marshal(map[string]any{"operator_message": map[string]string{"by": "human", "text": body}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := db.Exec(`INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note',?)`, run, string(data))
	if err != nil {
		t.Fatal(err)
	}
	seq, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return seq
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

func checkTaskInputRequestCandidates(t *testing.T) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	run := actionRun(t, s, ref, "maestro", "")
	inputRequest(t, s, run, "first literal without a message", "items")
	seq := inputEvent(t, s.db, run, "late input")
	var at, payload string
	if err := s.db.QueryRow(`SELECT at,payload FROM events WHERE seq=?`, seq).Scan(&at, &payload); err != nil {
		t.Fatal(err)
	}
	inputRequest(t, s, run, "# Operator messages\n\n"+at+" "+payload+"\n\n# Maestro so far\n\n", "delta")
	seedTaskInputRequestNoise(t, s)
	delivered := actionRun(t, s, ref, "implement", "")
	for _, positions := range []string{
		`delivered_run=` + fmt.Sprint(delivered),
		`maestro_run=` + fmt.Sprint(run) + `,delivered_run=NULL`,
		`maestro_run=NULL`,
	} {
		if _, err := s.db.Exec(`UPDATE task_inputs SET `+positions+` WHERE source_event=?`, seq); err != nil {
			t.Fatal(err)
		}
		inputCount(t, s.db, taskInputRequests+`SELECT COUNT(*) FROM requests`, 2)
	}
	checkTaskInputRequestPlan(t, s)
	// The first literal predates the input; a later delta must not become its snapshot.
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, fmt.Sprintf(`SELECT COALESCE(maestro_run,0) FROM task_inputs WHERE source_event=%d`, seq), 0)
	inputCount(t, opened.db, `SELECT task_inputs_active FROM run_control`, 0)
	// An already-open writer can add genuine evidence after a previous Open.
	next := actionRun(t, s, ref, "maestro", "")
	inputRequest(t, s, next, "# Operator messages\n\n"+at+" "+payload+"\n\n# Maestro so far\n\n", "delta")
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, fmt.Sprintf(`SELECT maestro_run FROM task_inputs WHERE source_event=%d`, seq), next)
	inputCount(t, opened.db, `SELECT task_inputs_active FROM run_control`, 0)
}

func seedTaskInputRequestNoise(t *testing.T, s *Store) {
	addExecutionGoal(t, s, "unrelated", "a")
	for _, ref := range []graph.TaskRef{{GoalID: "g", ID: "b"}, {GoalID: "unrelated", ID: "a"}} {
		run := actionRun(t, s, ref, "maestro", "")
		if ref.GoalID == "g" {
			seq := inputEvent(t, s.db, run, "already positioned")
			delivered := actionRun(t, s, ref, "implement", "")
			if _, err := s.db.Exec(`UPDATE task_inputs SET maestro_run=?,delivered_run=? WHERE source_event=?`, run, delivered, seq); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := s.db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at) VALUES('unrelated','a','tell','no event source','now')`); err != nil {
				t.Fatal(err)
			}
		}
		for range 100 {
			inputRequest(t, s, run, strings.Repeat("unrelated history ", 512), "items")
		}
	}
}

func checkTaskInputRequestPlan(t *testing.T, s *Store) {
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN ` + taskInputRequests + `SELECT * FROM requests`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Log(plan)
	if !strings.Contains(plan, "events_run_kind (run_id=? AND kind=?)") {
		t.Fatalf("request history must use candidate run lookups before JSON: %s", plan)
	}
}

func taskInputHistoryText(t *testing.T, db *sql.DB) string {
	var text string
	if err := db.QueryRow(`SELECT group_concat(seq||':'||run_id||':'||at||':'||kind||':'||payload,'|') FROM (SELECT * FROM events ORDER BY seq)`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	return text
}

func inputRequest(t *testing.T, s *Store, run int64, text, variant string) {
	item := map[string]any{"type": "message", "role": "user", "content": []any{map[string]string{"type": "input_text", "text": text}}}
	fields := map[string]any{"Keep": 0, "Append": []any{map[string]any{"item": item}}}
	if variant == "items" {
		fields = map[string]any{"Items": []any{item}}
	}
	if variant == "refresh" {
		fields["Refresh"] = true
	}
	if variant == "compact" {
		fields["OutputSchema"] = map[string]any{"type": "object"}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), run, "model_request", string(data), time.Now()); err != nil {
		t.Fatal(err)
	}
}
