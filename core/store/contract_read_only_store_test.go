package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadOnlyStore(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StoreReadOnly", checkStoreReadOnly},
		{"ReadOnlyBeforeExecutionSchema", checkReadOnlyBeforeExecutionSchema},
		{"DesignDeliveriesReadOnly", checkDesignDeliveriesReadOnly},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkStoreReadOnly(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		root := t.TempDir()
		for _, path := range []string{filepath.Join(root, "missing.sqlite3"), filepath.Join(root, "absent", "core.sqlite3")} {
			if s, err := OpenReadOnly(path); err == nil {
				s.Close()
				t.Fatal("missing database accepted")
			}
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 0 {
			t.Fatalf("read created files: %v, %v", entries, err)
		}
	})
	t.Run("existing", checkReadOnlyExisting)
	t.Run("schema", checkReadOnlySchema)
	t.Run("control", checkReadOnlyControl)
	t.Run("wal", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "core.sqlite3")
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		r, err := OpenReadOnly(path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		// Commit on a separate writer after the read connection is established.
		ref := addTasks(t, s)
		if task, err := r.Task(context.Background(), ref); err != nil || task.ID != ref.ID {
			t.Fatalf("committed WAL task=%+v error=%v", task, err)
		}
	})
}

func checkReadOnlyBeforeExecutionSchema(t *testing.T) {
	path := executionProject(t)
	s := executionOldStore(t, path)
	ref := seedOldExecutionTasks(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := readDatabaseBytes(t, path)
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	control, err := r.ExecutionControl(ctx)
	if err != nil || control != (ExecutionControl{}) {
		t.Fatalf("old control %+v: %v", control, err)
	}
	if _, err := r.TaskExecution(ctx, ref); !errors.Is(err, ErrExecutionSchemaUnsupported) {
		t.Fatalf("old execution read: %v", err)
	}
	checkExecutionOldBoard(t, r, ref)
	checkReadOnlyWrites(t, r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, readDatabaseBytes(t, path)) {
		t.Fatal("old project modified")
	}
	// A prepared project is distinguishable from an unsupported old project.
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, err = OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	control, err = r.ExecutionControl(ctx)
	if err != nil || control != (ExecutionControl{Supported: true}) {
		t.Fatalf("prepared control %+v: %v", control, err)
	}
	if state, err := r.TaskExecution(ctx, ref); err != nil || state != (TaskExecution{}) {
		t.Fatalf("prepared execution %+v: %v", state, err)
	}
}

func seedOldExecutionTasks(t *testing.T, s *Store) graph.TaskRef {
	at := "2026-10-15T01:00:00Z"
	if _, err := s.db.Exec(`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('g','goal','spec',1,?)`, at); err != nil {
		t.Fatal(err)
	}
	for i, task := range []struct{ id, title, spec, status, touches string }{
		{"a", "first", "a spec", "ready", `["core/graph/"]`},
		{"b", "second", "b spec", "pending", `[]`},
		{"goal-review", "Goal 전체 리뷰", "이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.", "pending", `["core/graph/"]`},
	} {
		if _, err := s.db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,touches,seq,created_at,updated_at) VALUES('g',?,?,?,?,?,?,?,?)`, task.id, task.title, task.spec, task.status, task.touches, i+1, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO task_edges VALUES('g','g','a','b'),('g','g','a','goal-review'),('g','g','b','goal-review')`); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

func executionOldStore(t *testing.T, path string) *Store {
	definition := strings.Replace(schema, ",'paused'", "", 1)
	for _, line := range strings.Split(schema, "\n") {
		if strings.Contains(line, "execution_selected") || strings.Contains(line, "command_generation") || strings.Contains(line, "first_request_order") || strings.Contains(line, "execution_contract") || strings.Contains(line, "auto_start") {
			definition = strings.Replace(definition, line+"\n", "", 1)
		}
	}
	definition = strings.Replace(definition, "  target TEXT NOT NULL DEFAULT '',\n", "  target TEXT NOT NULL DEFAULT '');\n", 1)
	return runsStoreWithDefinition(t, path, "native", definition)
}

func readDatabaseBytes(t *testing.T, path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkReadOnlyWrites(t *testing.T, r *Store) {
	ctx := context.Background()
	for _, query := range []string{
		"INSERT INTO goals(id,title,spec,created_at) VALUES('new','new','new','now')",
		"UPDATE tasks SET title='changed'", "DELETE FROM tasks", "CREATE TABLE unwanted(id INTEGER)",
	} {
		if _, err := r.db.Exec(query); err == nil {
			t.Fatalf("read connection allowed %s", query)
		}
	}
	if err := r.AddGoal(ctx, graph.Goal{ID: "new", Title: "new"}, nil, nil); err == nil {
		t.Fatal("store writer succeeded on read connection")
	}
	// Replaced connections must be read-only too, even if query_only is disabled.
	r.db.SetMaxIdleConns(0)
	conn, err := r.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var queryOnly int
	if err := conn.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		t.Fatalf("replacement query_only=%d error=%v", queryOnly, err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE tasks SET title='changed'"); err == nil {
		t.Fatal("mode=ro allowed a write after query_only was disabled")
	}
}

func checkExecutionOldBoard(t *testing.T, r *Store, ref graph.TaskRef) {
	ctx := context.Background()
	if task, err := r.Task(ctx, ref); err != nil || task.ID != ref.ID {
		t.Fatalf("old task %+v: %v", task, err)
	}
	if goals, err := r.Goals(ctx); err != nil || len(goals) != 1 {
		t.Fatalf("old goals %+v: %v", goals, err)
	}
	if _, err := r.GoalBySeq(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.TaskBySeq(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if edges, err := r.Edges(ctx, "g"); err != nil || len(edges) != 3 {
		t.Fatalf("old edges %+v: %v", edges, err)
	}
	if _, err := r.Runs(ctx, ref, nil); err != nil {
		t.Fatal(err)
	}
}

func checkReadOnlySchema(t *testing.T) {
	for _, mutation := range []string{"ALTER TABLE tasks DROP COLUMN compare", "DROP TABLE events"} {
		path := filepath.Join(t.TempDir(), "core.sqlite3")
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(mutation); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		before := readDatabaseBytes(t, path)
		r, err := OpenReadOnly(path)
		if !errors.Is(err, ErrReadSchemaUnsupported) {
			if r != nil {
				r.Close()
			}
			t.Fatalf("unsupported schema accepted: %v", err)
		}
		if !reflect.DeepEqual(before, readDatabaseBytes(t, path)) {
			t.Fatal("unsupported schema was modified")
		}
	}
	path := filepath.Join(t.TempDir(), "empty.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE unrelated(id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenReadOnly(path); !errors.Is(err, ErrReadSchemaUnsupported) {
		if s != nil {
			s.Close()
		}
		t.Fatalf("unrelated database error=%v", err)
	}
}

// A replacement binary reads the contract before its write open adds board columns.
func checkReadOnlyControl(t *testing.T) {
	ctx := context.Background()
	s, path := newExecutionStore(t)
	for _, step := range []struct {
		mutation string
		want     error
	}{
		{"UPDATE run_control SET command_generation=4", nil},
		{"ALTER TABLE goals DROP COLUMN priority", nil},
		{"ALTER TABLE goals DROP COLUMN first_request_order", ErrExecutionSchemaUnsupported},
		{"DROP TABLE tasks", ErrReadSchemaUnsupported},
	} {
		if _, err := s.db.Exec(step.mutation); err != nil {
			t.Fatal(err)
		}
		control, err := ReadExecutionControl(ctx, path)
		if step.want != nil {
			if !errors.Is(err, step.want) {
				t.Fatalf("%s: %+v %v", step.mutation, control, err)
			}
			continue
		}
		if err != nil || !control.Supported || control.Contract != 1 || control.Generation != 4 {
			t.Fatalf("%s: %+v %v", step.mutation, control, err)
		}
	}
}

func checkReadOnlyExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db # space.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	// General Open fills these numbers; a read must leave them untouched.
	if _, err := s.db.Exec("UPDATE tasks SET seq=NULL WHERE goal_id=? AND id<>?", ref.GoalID, ref.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := readDatabaseBytes(t, path)
	filesBefore, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	checkReadOnlyFiles(t, path, filesBefore)
	ctx := context.Background()
	if task, err := r.Task(ctx, ref); err != nil || task.ID != ref.ID {
		t.Fatalf("read task=%+v err=%v", task, err)
	}
	if _, err := r.Goals(ctx); err != nil {
		t.Fatal(err)
	}
	checkReadOnlyWrites(t, r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	checkReadOnlyFiles(t, path, filesBefore)
	if after := readDatabaseBytes(t, path); !bytes.Equal(before, after) {
		t.Fatal("database schema or data changed after reads and rejected writes")
	}
}

func checkDesignDeliveriesReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "design.sqlite3")
	chat, empty := seedReadOnlyDeliveries(t, path)
	ctx := context.Background()
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	// Inspect initialization before any delivery query can conceal a missing fill.
	var source int64
	var choices bool
	designError(t, s.db.QueryRow(`SELECT source_turn_id,accepts_choices FROM design_turns WHERE chat_id=? AND kind='review'`, chat).Scan(&source, &choices), nil)
	want, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if len(want) != 3 || source != want[0].ID || !choices || want[1].SourceTurnID == nil || *want[1].SourceTurnID != source || !want[1].AcceptsChoices {
		t.Fatalf("Open did not initialize review source: %+v, source=%d choices=%t", want, source, choices)
	}
	for i, state := range []string{"done", "ready", "queued"} {
		if want[i].Delivery != state || (i > 0 && want[i-1].ID >= want[i].ID) {
			t.Fatalf("delivery state/order: %+v", want)
		}
	}
	designError(t, s.Close(), nil)
	before := readDatabaseBytes(t, path)
	r, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer r.Close()
	got, err := r.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read-only deliveries=%+v, writer=%+v", got, want)
	}
	for _, id := range []int64{empty, chat + empty + 100} {
		got, err := r.DesignDeliveries(ctx, id)
		designError(t, err, nil)
		if got != nil {
			t.Fatalf("empty/missing chat %d: %+v", id, got)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = r.DesignDeliveries(canceled, chat)
	designError(t, err, context.Canceled)
	designError(t, r.Close(), nil)
	if !bytes.Equal(before, readDatabaseBytes(t, path)) {
		t.Fatal("delivery reads changed database schema or rows")
	}
	t.Run("SQL error", func(t *testing.T) {
		s, err := Open(path)
		designError(t, err, nil)
		defer s.Close()
		_, err = s.db.Exec(`ALTER TABLE design_turns RENAME COLUMN edit_version TO unavailable_version`)
		designError(t, err, nil)
		r, err := OpenReadOnly(path)
		designError(t, err, nil)
		defer r.Close()
		if _, err := r.DesignDeliveries(ctx, chat); err == nil || !strings.Contains(err.Error(), "edit_version") {
			t.Fatalf("delivery SQL error hidden: %v", err)
		}
	})
}

func seedReadOnlyDeliveries(t *testing.T, path string) (int64, int64) {
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	ctx, at := context.Background(), designAt()
	d, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{Text: "proposal", AcceptsChoices: true}, at)
	designError(t, err, nil)
	run := fieldRun(t, s, "design", `{"draft_action":{"action":"review","revision":1,"goal":"draft"}}`, false)
	designError(t, s.AnswerDesignTurnThen(ctx, d.ID, run, "proposal", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	_, err = s.AcceptDesignTurn(ctx, d.ChatID, queueInput("read-only-queue"), at)
	designError(t, err, nil)
	empty, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	// Model a pre-queue writer: Open, not a display query, must fill the source.
	_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=NULL,accepts_choices=0 WHERE chat_id=? AND kind='review'`, d.ChatID)
	designError(t, err, nil)
	var before, after int64
	designError(t, s.db.QueryRow(`SELECT total_changes()`).Scan(&before), nil)
	stored, err := s.DesignDeliveries(ctx, d.ChatID)
	designError(t, err, nil)
	designError(t, s.db.QueryRow(`SELECT total_changes()`).Scan(&after), nil)
	if len(stored) != 3 || stored[1].SourceTurnID != nil || stored[1].AcceptsChoices || before != after {
		t.Fatalf("writer delivery query supplemented source: %+v, changes %d -> %d", stored, before, after)
	}
	designError(t, s.Close(), nil)
	return d.ChatID, empty
}

func checkReadOnlyFiles(t *testing.T, path string, before []os.DirEntry) {
	after, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool)
	for _, file := range before {
		known[file.Name()] = true
	}
	for _, file := range after {
		if !known[file.Name()] && file.Name() != filepath.Base(path)+"-wal" && file.Name() != filepath.Base(path)+"-shm" {
			t.Fatalf("read created unexpected file %s", file.Name())
		}
	}
}
