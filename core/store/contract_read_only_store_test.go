package store

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"modernc.org/sqlite"
)

func TestReadOnlyStore(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StoreReadOnly", checkStoreReadOnly},
		{"RelatedGoals", checkReadRelatedGoals},
		{"ReadOnlyBeforeExecutionSchema", checkReadOnlyBeforeExecutionSchema},
		{"ReadOnlyControlColumns", checkReadOnlyControlColumns},
		{"DesignDeliveriesReadOnly", checkDesignDeliveriesReadOnly},
		{"DesignChoiceSnapshot", checkDesignChoiceSnapshot},
		{"GoalCardSnapshot", checkGoalCardSnapshot},
		{"GoalCardErrors", checkGoalCardErrors},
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
	definition = strings.Replace(definition, "  id INTEGER PRIMARY KEY CHECK (id = 1),\nCREATE TABLE IF NOT EXISTS design_chats", "  id INTEGER PRIMARY KEY CHECK (id = 1));\nCREATE TABLE IF NOT EXISTS design_chats", 1)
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
	for _, mutation := range []string{"ALTER TABLE goals DROP COLUMN related_goals", "ALTER TABLE tasks DROP COLUMN compare", "ALTER TABLE tasks DROP COLUMN checks", "DROP TABLE events"} {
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
	t.Run("design read columns", checkReadOnlyDesignColumns)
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

func checkReadOnlyDesignColumns(t *testing.T) {
	for _, column := range []struct{ table, name string }{
		{"design_turns", "choice_closed_at"},
		{"design_turns", "decision"},
		{"design_turns", "source_turn_id"},
		{"design_chats", "checkpoint"},
		{"design_turns", "answers"},
	} {
		t.Run(column.table+"."+column.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "design.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			ctx, at := context.Background(), designAt()
			chat, turn := newDesignChat(t, s, "stored text", at)
			designError(t, s.AnswerDesignTurn(ctx, turn, 0, "stored answer", DesignTurnMeta{}, at), nil)
			if column.name == "source_turn_id" {
				_, err = s.db.Exec(`DROP INDEX design_answer_source`)
				designError(t, err, nil)
			}
			_, err = s.db.Exec("ALTER TABLE " + column.table + " DROP COLUMN " + column.name)
			designError(t, err, nil)
			designError(t, s.Close(), nil)
			before := readDatabaseBytes(t, path)
			r, err := OpenReadOnly(path)
			if r != nil {
				r.Close()
			}
			designError(t, err, ErrReadSchemaUnsupported)
			if !bytes.Equal(before, readDatabaseBytes(t, path)) {
				t.Fatal("unsupported design schema was modified")
			}
			s, err = Open(path)
			designError(t, err, nil)
			designError(t, s.Close(), nil)
			r, err = OpenReadOnly(path)
			designError(t, err, nil)
			defer r.Close()
			chats, err := r.DesignChats(ctx)
			designError(t, err, nil)
			_, turns, err := r.DesignChat(ctx, chat)
			designError(t, err, nil)
			if len(chats) != 1 || chats[0].ID != chat || len(turns) != 1 || turns[0].ID != turn || turns[0].Text != "stored text" || turns[0].Answer != "stored answer" {
				t.Fatal("write Open did not restore design reads", chats, turns)
			}
		})
	}
}

func checkReadOnlyControlColumns(t *testing.T) {
	s, path := newExecutionStore(t)
	seedOldControl(t, s, true)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	want := ExecutionControl{Supported: true, AutoStart: true, Generation: 7}
	before, err := ReadExecutionControl(context.Background(), path)
	if err != nil || before != want {
		t.Fatal(before, err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	assertControlColumns(t, s, "id,auto_start,command_generation,attempt_choices_active,task_inputs_active")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := ReadExecutionControl(context.Background(), path)
	if err != nil || after != want {
		t.Fatal(after, err)
	}
}

func checkReadOnlyControl(t *testing.T) {
	ctx := context.Background()
	s, path := newExecutionStore(t)
	for _, step := range []struct {
		mutation string
		want     error
	}{
		{"UPDATE run_control SET auto_start=1,command_generation=4", nil},
		{"ALTER TABLE run_control ADD COLUMN execution_contract INTEGER NOT NULL DEFAULT 0", nil},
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
		if err != nil || !control.Supported || !control.AutoStart || control.Generation != 4 {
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

func checkDesignChoiceSnapshot(t *testing.T) {
	for _, action := range []string{"close", "answer"} {
		t.Run(action, func(t *testing.T) { checkDesignChoiceRead(t, action) })
	}
}

func checkDesignChoiceRead(t *testing.T, action string) {
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	path := filepath.Join(t.TempDir(), "choice.sqlite3")
	writer, err := Open(path)
	designError(t, err, nil)
	defer writer.Close()
	d, queued, run := choiceSource(t, writer)
	publishChoice(t, writer, d, run)
	_, err = writer.CancelDesignQueue(ctx, d.ChatID, queued.ID, queued.EditVersion, designAt())
	designError(t, err, nil)
	before, turnsBefore, err := writer.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if before.PendingChoiceID != d.ID || !before.Pending || len(turnsBefore) != 2 || !turnsBefore[0].ChoiceClosedAt.IsZero() || turnsBefore[1].Kind == "answer" {
		t.Fatal("fixture requires an unanswered open card", before, turnsBefore)
	}
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	updated := false
	var answer DesignDelivery
	wrapGoalCardRead(t, reader, path, "FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id WHERE t.chat_id=? ORDER BY t.id", func() {
		updated = true
		if action == "close" {
			designError(t, writer.CloseDesignChoice(ctx, d.ChatID, d.ID, designAt()), nil)
		} else {
			answer, err = writer.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {Text: "free"}}, DesignTurnInput{RequestID: "snapshot-answer"}, designAt())
			designError(t, err, nil)
		}
	})
	chat, turns, err := reader.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if !updated || !reflect.DeepEqual(chat, before) || !reflect.DeepEqual(turns, turnsBefore) {
		t.Fatalf("mixed choice snapshot after %s: chat=%+v turns=%+v; want %+v %+v; updated=%t", action, chat, turns, before, turnsBefore, updated)
	}
	after, turnsAfter, err := writer.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if after.PendingChoiceID != 0 {
		t.Fatal("writer left card pending", after)
	}
	checkDesignChoiceCommit(t, action, after, turnsAfter, d.ID, answer.ID)
	chat, turns, err = reader.DesignChatSnapshot(ctx, d.ChatID)
	designError(t, err, nil)
	if !reflect.DeepEqual(chat, after) || !reflect.DeepEqual(turns, turnsAfter) {
		t.Fatalf("next choice snapshot missed %s commit: chat=%+v turns=%+v; want %+v %+v", action, chat, turns, after, turnsAfter)
	}
}

func checkDesignChoiceCommit(t *testing.T, action string, chat DesignChat, turns []DesignDelivery, source, answer int64) {
	if action == "close" {
		if chat.Pending || len(turns) != 2 || !turns[0].ChoiceClosedAt.Equal(designAt()) {
			t.Fatal("close did not persist", chat, turns)
		}
		return
	}
	if len(turns) != 3 || turns[2].ID != answer || turns[2].Kind != "answer" || turns[2].SourceTurnID == nil || *turns[2].SourceTurnID != source || len(turns[2].Answers) == 0 {
		t.Fatal("answer did not persist", answer, turns)
	}
}

func checkGoalCardSnapshot(t *testing.T) {
	for _, query := range []string{"FROM tasks", "FROM task_edges"} {
		t.Run(query, func(t *testing.T) { checkGoalCardUpdate(t, query) })
	}
}

func checkGoalCardUpdate(t *testing.T, query string) {
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	path := filepath.Join(t.TempDir(), "card.sqlite3")
	writer, err := Open(path)
	designError(t, err, nil)
	defer writer.Close()
	seedUpdateGoal(t, writer)
	goal, err := writer.Goal(ctx, "g")
	designError(t, err, nil)
	tasks, err := writer.Tasks(ctx, "g")
	designError(t, err, nil)
	edges, err := writer.Edges(ctx, "g")
	designError(t, err, nil)
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	updated := false
	wrapGoalCardRead(t, reader, path, query, func() {
		updated = true
		patch := `{"id":"g","goal":{"title":"new goal","spec":"new goal spec","summary":"new summary","design":"new design"},"update":[{"id":"a","title":"new first","spec":"new first spec","touches":["core/store/"],"allowed":["core/store/"],"brief":{"why":"new why","what":"new what","how":"new how"},"checks":[["go","test","./core/store"]]}],"add":[{"id":"c","title":"third","spec":"third spec","deps":["b"],"touches":["core/store/"]}]}`
		_, err := writer.UpdateGoal(ctx, []byte(patch), "human")
		designError(t, err, nil)
	})
	checkGoalCardState(t, ctx, reader, goal, tasks, edges)
	if !updated {
		t.Fatal("competing update did not run")
	}
	goal, err = writer.Goal(ctx, "g")
	designError(t, err, nil)
	tasks, err = writer.Tasks(ctx, "g")
	designError(t, err, nil)
	edges, err = writer.Edges(ctx, "g")
	designError(t, err, nil)
	if goal.Title != "new goal" || len(tasks) != 4 || !slices.Contains(edges, graph.Edge{GoalID: "g", FromGoal: "g", From: "c", To: "goal-review"}) {
		t.Fatalf("competing update did not persist: %+v %+v %+v", goal, tasks, edges)
	}
	checkGoalCardState(t, ctx, reader, goal, tasks, edges)
	checkReadOnlyWrites(t, reader)
}

func checkGoalCardState(t *testing.T, ctx context.Context, s *Store, wantGoal graph.Goal, wantTasks []graph.Task, wantEdges []graph.Edge) {
	goal, tasks, edges, err := s.GoalCard(ctx, "g")
	designError(t, err, nil)
	slices.SortFunc(tasks, func(a, b graph.Task) int { return strings.Compare(a.ID, b.ID) })
	if !reflect.DeepEqual(goal, wantGoal) || !reflect.DeepEqual(tasks, wantTasks) || !reflect.DeepEqual(edges, wantEdges) {
		t.Fatalf("mixed card snapshot: goal=%+v tasks=%+v edges=%+v; want %+v %+v %+v", goal, tasks, edges, wantGoal, wantTasks, wantEdges)
	}
	var defs []map[string]any
	for _, task := range tasks {
		var deps []string
		for _, edge := range edges {
			if edge.To != task.ID {
				continue
			}
			dep := edge.From
			if edge.SourceGoal() != goal.ID {
				dep = edge.SourceGoal() + "/" + dep
			}
			deps = append(deps, dep)
		}
		defs = append(defs, goalTaskDefinition(task, deps))
	}
	data, err := json.Marshal(map[string]any{"id": goal.ID, "title": goal.Title, "summary": goal.Summary, "spec": goal.Spec, "design": goal.Design, "tasks": defs})
	designError(t, err, nil)
	_, _, _, err = graph.ParseGoalSpec(data)
	designError(t, err, nil)
}

func wrapGoalCardRead(t *testing.T, s *Store, path, query string, beforeRead func()) {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{"mode": {"ro"}, "_pragma": {"query_only(ON)", "foreign_keys(ON)", "busy_timeout(5000)"}}.Encode()
	connector, err := sqlite.NewConnector(u.String())
	designError(t, err, nil)
	designError(t, s.db.Close(), nil)
	s.db = sql.OpenDB(goalCardConnector{connector, query, beforeRead})
	s.db.SetMaxOpenConns(1)
}

type goalCardConnector struct {
	driver.Connector
	query      string
	beforeRead func()
}

func (c goalCardConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &goalCardConnection{conn.(changeDriverConn), c.query, c.beforeRead}, nil
}

type goalCardConnection struct {
	changeDriverConn
	query      string
	beforeRead func()
}

func (c *goalCardConnection) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, c.query) && c.beforeRead != nil {
		call := c.beforeRead
		c.beforeRead = nil
		call()
	}
	return c.changeDriverConn.QueryContext(ctx, query, args)
}

func checkGoalCardErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "card.sqlite3")
	writer, err := Open(path)
	designError(t, err, nil)
	defer writer.Close()
	seedUpdateGoal(t, writer)
	reader, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer reader.Close()
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, _, err = reader.GoalCard(canceled, "g")
	designError(t, err, context.Canceled)
	_, _, _, err = reader.GoalCard(ctx, "absent")
	designError(t, err, ErrGoalNotFound)
	// The read-error fixture removes tables referenced by the input trigger.
	_, err = writer.db.Exec(`DROP TRIGGER task_inputs_add`)
	designError(t, err, nil)
	for _, table := range []string{"goals", "tasks", "task_edges"} {
		t.Run(table+" SQL error", func(t *testing.T) {
			_, err := writer.db.Exec("ALTER TABLE " + table + " RENAME TO unavailable")
			designError(t, err, nil)
			_, _, _, err = reader.GoalCard(ctx, "g")
			if err == nil || !strings.Contains(err.Error(), table) {
				t.Fatalf("SQL error hidden: %v", err)
			}
			if reader.db.Stats().InUse != 0 {
				t.Fatal("failed read retained its connection")
			}
			_, err = writer.db.Exec("ALTER TABLE unavailable RENAME TO " + table)
			designError(t, err, nil)
			_, _, _, err = reader.GoalCard(ctx, "g")
			designError(t, err, nil)
		})
	}
	designError(t, reader.Close(), nil)
	if _, _, _, err := reader.GoalCard(ctx, "g"); err == nil {
		t.Fatal("closed database accepted")
	}
}
