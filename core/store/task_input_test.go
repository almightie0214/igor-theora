package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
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
		{"open writer and reopened writer", checkTaskInputOldWriters},
		{"backfill writer contention", checkTaskInputContention},
		{"trigger rollback", checkTaskInputTriggerFailure},
		{"backfill rollback", checkTaskInputFillFailure},
		{"human wait storage", checkTaskInputWait},
		{"consumed and pending Items history", func(t *testing.T) { checkTaskInputHistory(t, "items") }},
		{"consumed and pending Append history", func(t *testing.T) { checkTaskInputHistory(t, "delta") }},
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

func inputMessages(s *Store, ref graph.TaskRef) ([]Event, error) {
	logs, err := s.TaskLog(context.Background(), ref, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	var messages []Event
	for _, log := range logs {
		for _, event := range log.Events {
			var payload map[string]json.RawMessage
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &payload) == nil && len(payload["operator_message"]) > 0 {
				messages = append(messages, event)
			}
		}
	}
	sort.Slice(messages, func(i, j int) bool {
		if messages[i].At.Equal(messages[j].At) {
			return messages[i].Seq < messages[j].Seq
		}
		return messages[i].At.Before(messages[j].At)
	})
	return messages, nil
}

func taskInputOldSchema() string {
	start := strings.Index(schema, "CREATE TABLE IF NOT EXISTS task_inputs (")
	end := strings.Index(schema, "CREATE TABLE IF NOT EXISTS model_usage (")
	definition := schema[:start] + schema[end:]
	return strings.Replace(definition, ",\n  task_inputs_active INTEGER NOT NULL DEFAULT 0 CHECK (task_inputs_active IN (0,1))", "", 1)
}

func taskInputOldStore(t *testing.T) (*Store, string, int64) {
	path := filepath.Join(t.TempDir(), "inputs.sqlite3")
	s := runsStoreWithDefinition(t, path, "native", taskInputOldSchema())
	ref := addTasks(t, s)
	id := actionRun(t, s, ref, "implement", "")
	return s, path, id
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

func checkTaskInputOldWriters(t *testing.T) {
	old, path, run := taskInputOldStore(t)
	first := inputEvent(t, old.db, run, "before")
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputEvent(t, old.db, run, "already open")
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	// Applying the old schema is the SQL part of its Open; it must not unlink the trigger.
	db, err := sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(taskInputOldSchema()); err != nil {
		t.Fatal(err)
	}
	inputEvent(t, db, run, "reopened")
	if _, err := db.Exec(`INSERT INTO task_inputs(goal_id,task_id,kind,body,created_at,source_event) VALUES('g','a','tell','duplicate','now',?)`, first); err == nil {
		t.Fatal("duplicate event source accepted")
	}
	var bodies string
	if err := db.QueryRow(`SELECT group_concat(body,'|') FROM (SELECT body FROM task_inputs ORDER BY id)`).Scan(&bodies); err != nil || bodies != "before|already open|reopened" {
		t.Fatal(bodies, err)
	}
	inputCount(t, db, `SELECT COUNT(*) FROM task_inputs i JOIN events e ON e.seq=i.source_event WHERE i.source_run=e.run_id AND i.created_at=e.at`, 3)
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, `SELECT COUNT(*) FROM task_inputs`, 3)
}

func checkTaskInputContention(t *testing.T) {
	s, path, run := taskInputOldStore(t)
	inputEvent(t, s.db, run, "backfill")
	other := writerWaitDB(t, path)
	const write = `INSERT INTO events(run_id,at,kind,payload) VALUES(?,'2026-01-01T00:00:00Z','note','{"operator_message":{"text":"contender"}}')`
	var attempted bool
	var collision error
	t.Cleanup(func() { s.Close() })
	wrapWriterWait(t, s, path, nil, func() {
		attempted = true
		_, collision = other.Exec(write, run)
	})
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if err := ensureTaskInputs(context.Background(), tx); err != nil {
		t.Fatal(err)
	}
	var coded interface{ Code() int }
	if !attempted || !errors.As(collision, &coded) || coded.Code()&255 != 5 {
		t.Fatalf("competing writer did not hit the installation lock: %t %v", attempted, collision)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(write, run); err != nil {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 2)
	inputCount(t, s.db, `SELECT COUNT(DISTINCT source_event) FROM task_inputs`, 2)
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

func checkTaskInputFillFailure(t *testing.T) {
	s, path, run := taskInputOldStore(t)
	inputEvent(t, s.db, run, "first")
	inputEvent(t, s.db, run, "fail")
	start := strings.Index(schema, "CREATE TABLE IF NOT EXISTS task_inputs (")
	end := strings.Index(schema, "CREATE TABLE IF NOT EXISTS model_usage (")
	if _, err := s.db.Exec(schema[start:end] + `CREATE TRIGGER reject_fill BEFORE INSERT ON task_inputs WHEN NEW.body='fail' BEGIN SELECT RAISE(ABORT,'fill failure'); END`); err != nil {
		t.Fatal(err)
	}
	before := taskInputHistoryText(t, s.db)
	if opened, err := Open(path); err == nil {
		opened.Close()
		t.Fatal("accepted failing backfill")
	} else if !strings.Contains(err.Error(), "fill failure") {
		t.Fatal(err)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM task_inputs`, 0)
	inputCount(t, s.db, `SELECT COUNT(*) FROM sqlite_master WHERE name='task_inputs_add'`, 0)
	inputCount(t, s.db, `SELECT COUNT(*) FROM pragma_table_info('run_control') WHERE name='task_inputs_active'`, 0)
	if before != taskInputHistoryText(t, s.db) {
		t.Fatal("failed fill changed original history")
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_fill`); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, `SELECT COUNT(*) FROM task_inputs`, 2)
}

func checkTaskInputHistory(t *testing.T, variant string) {
	s, path, run := taskInputOldStore(t)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	first := inputEvent(t, s.db, run, "consumed")
	maestro := actionRun(t, s, ref, "maestro", "")
	if err := s.AppendEvent(context.Background(), maestro, "note", fmt.Sprintf(`{"maestro_trigger":{"kind":"message","message_seq":%d}}`, first), time.Now()); err != nil {
		t.Fatal(err)
	}
	second := inputEvent(t, s.db, maestro, "in snapshot")
	secondTwin := inputEvent(t, s.db, maestro, "in snapshot")
	messages, err := inputMessages(s, ref)
	if err != nil {
		t.Fatal(err)
	}
	packet := "# Operator messages\n\n"
	for _, e := range messages {
		packet += e.At.Format(time.RFC3339) + " " + e.Payload + "\n"
	}
	packet += "\n# Maestro so far\n\n"
	late := inputEvent(t, s.db, maestro, "after snapshot")
	duplicate := inputEvent(t, s.db, maestro, "in snapshot")
	inputRequest(t, s, maestro, packet, variant)
	afterRequest := inputEvent(t, s.db, maestro, "in snapshot")
	inputRequest(t, s, maestro, packet, "delta")
	failed := actionRun(t, s, ref, "maestro", graph.Interrupted)
	if err := s.AppendEvent(context.Background(), failed, "note", fmt.Sprintf(`{"maestro_trigger":{"kind":"message","message_seq":%d}}`, late), time.Now()); err != nil {
		t.Fatal(err)
	}
	inputRequest(t, s, failed, packet, "delta")
	// The old run-ID heuristic hides this tell; the queue must retain it.
	actionRun(t, s, ref, "implement", "")
	before := taskInputHistoryText(t, s.db)
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	for _, row := range []struct{ seq, processed int64 }{{first, maestro}, {second, maestro}, {secondTwin, maestro}, {late, 0}, {duplicate, 0}, {afterRequest, 0}} {
		inputCount(t, opened.db, fmt.Sprintf(`SELECT COALESCE(maestro_run,0) FROM task_inputs WHERE source_event=%d`, row.seq), row.processed)
	}
	inputCount(t, opened.db, `SELECT COUNT(*) FROM task_inputs WHERE delivered_run IS NULL`, 6)
	if before != taskInputHistoryText(t, s.db) {
		t.Fatal("fill changed source records")
	}
	checkTaskInputContinuation(t, s, opened, path, run)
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

func checkTaskInputContinuation(t *testing.T, s, opened *Store, path string, source int64) {
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	seq := inputEvent(t, s.db, source, "answer")
	if err := s.AppendEvent(context.Background(), source, "note", `{"operator_answer":{"Answer":"answer","by":"maestro"}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	continued := actionRun(t, s, ref, "implement", "")
	if err := s.AppendEvent(context.Background(), continued, "note", fmt.Sprintf(`{"continued_from":%d}`, source), time.Now()); err != nil {
		t.Fatal(err)
	}
	text := "# Operator answer\n\n질문: q\n답: answer\nworktree는 그대로다. 답을 반영해 계속하라."
	inputRequest(t, s, continued, text, "refresh")
	inputRequest(t, s, continued, text, "compact")
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, fmt.Sprintf(`SELECT COALESCE(delivered_run,0) FROM task_inputs WHERE source_event=%d`, seq), 0)
	inputRequest(t, s, continued, text, "delta")
	duplicate := inputEvent(t, s.db, source, "answer")
	if err := s.AppendEvent(context.Background(), source, "note", `{"operator_answer":{"Answer":"answer","by":"maestro"}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	inputRequest(t, s, continued, text, "delta")
	ambiguousA := inputEvent(t, s.db, source, "ambiguous")
	ambiguousB := inputEvent(t, s.db, source, "ambiguous")
	if err := s.AppendEvent(context.Background(), source, "note", `{"operator_answer":{"Answer":"ambiguous","by":"maestro"}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	next := actionRun(t, s, ref, "implement", "")
	if err := s.AppendEvent(context.Background(), next, "note", fmt.Sprintf(`{"continued_from":%d}`, source), time.Now()); err != nil {
		t.Fatal(err)
	}
	inputRequest(t, s, next, strings.Replace(text, "답: answer", "답: ambiguous", 1), "delta")
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	inputCount(t, opened.db, fmt.Sprintf(`SELECT delivered_run FROM task_inputs WHERE source_event=%d`, seq), continued)
	inputCount(t, opened.db, fmt.Sprintf(`SELECT COALESCE(delivered_run,0) FROM task_inputs WHERE source_event=%d`, duplicate), 0)
	for _, id := range []int64{ambiguousA, ambiguousB} {
		inputCount(t, opened.db, fmt.Sprintf(`SELECT COALESCE(delivered_run,0) FROM task_inputs WHERE source_event=%d`, id), 0)
	}
	before, err := inputMessages(s, ref)
	if err != nil {
		t.Fatal(err)
	}
	after, err := inputMessages(opened, ref)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(after, err)
	}
}
