package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestOpenAddsRunModelColumn(t *testing.T) {
	t.Run("recent", checkRunModelWindow)
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	definition := strings.Replace(schema, "  model TEXT NOT NULL DEFAULT '',\n", "", 1)
	s := runsStoreWithDefinition(t, path, "native", definition)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := seedRunModelRows(t, s, ref, at)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	want := []string{"codex/gpt-6-luna", "", "", ""}
	for n := range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := s.Runs(ctx, ref, nil)
		if err != nil || len(runs) != 4 {
			t.Fatalf("runs=%+v err=%v", runs, err)
		}
		for i, run := range runs {
			if run.Model != want[i] {
				t.Fatalf("open %d run %d model=%q want=%q", n, i, run.Model, want[i])
			}
		}
		if n == 0 {
			if err := s.FinishRun(ctx, ids[3], "interrupted", graph.Interrupted, "", Usage{}, at); err != nil {
				t.Fatal(err)
			}
			want[3] = "codex/gpt-6-luna"
			finished, err := s.LastRun(ctx, ref, "implement")
			if err != nil || finished.Model != want[3] {
				t.Fatalf("finished=%+v err=%v", finished, err)
			}
			// An added event must not rewrite an already recorded terminal model.
			if err := s.AppendEvent(ctx, ids[0], "model_response", `{"Provider":"codex","Model":"changed"}`, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Build terminal and running rows using only the pre-model columns.
func seedRunModelRows(t *testing.T, s *Store, ref graph.TaskRef, at time.Time) []int64 {
	ctx := context.Background()
	var ids []int64
	for i, responses := range [][]string{
		{`{"Provider":"codex","Model":"gpt-6.1-sol"}`, `{"Provider":"codex","Model":"gpt-6-luna"}`},
		{`{"Provider":"codex"}`}, nil,
		{`{"Provider":"codex","Model":"gpt-6-luna"}`},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		for _, payload := range responses {
			if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
				t.Fatal(err)
			}
		}
		if i < 3 {
			if _, err := s.db.Exec("UPDATE runs SET status='succeeded',finished_at=? WHERE id=?", timestamp(at), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	return ids
}

// Simulate old children that INSERT and finish without naming the new column.
func checkRunModelWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	for i, age := range []time.Duration{time.Hour, 8 * 24 * time.Hour, time.Hour} {
		id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at.Add(-age)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, "model_response", `{"Provider":"codex","Model":"gpt-6-luna"}`, at); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if _, err := s.db.Exec("UPDATE runs SET status='succeeded',finished_at=? WHERE id=?", timestamp(at.Add(-age)), id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := s.Runs(ctx, ref, nil)
		if err != nil || len(runs) != 3 {
			t.Fatalf("runs=%+v err=%v", runs, err)
		}
		for i, want := range []string{"codex/gpt-6-luna", "", ""} {
			if runs[i].Model != want {
				t.Fatalf("run %d model=%q want=%q", i, runs[i].Model, want)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAddRunModelColumnRollsBackFailedUpdate(t *testing.T) {
	s := newStore(t)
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
	if _, err := s.db.Exec("ALTER TABLE runs DROP COLUMN model"); err != nil {
		t.Fatal(err)
	}
	err = addRunModelColumn(s.db, func(ctx context.Context, conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `CREATE TEMP TRIGGER run_model_error BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT,'injected model UPDATE error'); END`); err != nil {
			return err
		}
		return fillRunModelColumn(ctx, conn)
	})
	if err == nil || !strings.Contains(err.Error(), "injected model UPDATE error") {
		t.Fatalf("fill error=%v", err)
	}
	found, err := columnExists(s.db, "runs", "model")
	if err != nil || found {
		t.Fatalf("failed fill left column: found=%v err=%v", found, err)
	}
	if err := addRunModelColumn(s.db, fillRunModelColumn); err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != 1 || runs[0].Model != "codex/gpt-6-luna" {
		t.Fatalf("retry runs=%+v err=%v", runs, err)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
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
		if err != nil || count != 14 {
			t.Fatalf("tables = %d, %v; want 14", count, err)
		}
	}
}

func TestOpenAddsCachedColumnToOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", "{}", Usage{Input: 5, Output: 3}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("ALTER TABLE runs DROP COLUMN cached_input_tokens"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for n := range 2 {
		t.Run(fmt.Sprintf("reopen-%d", n+1), func(t *testing.T) {
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			}()
			// Reading the old row also verifies the added column has default zero.
			runs, err := s.Runs(ctx, ref, nil)
			if err != nil || len(runs) == 0 || runs[0].Usage != (Usage{Input: 5, Output: 3}) {
				t.Fatalf("old usage after reopen: %+v, %v", runs, err)
			}
			id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			usage := Usage{Input: 5, Output: 3, CachedInput: 2}
			if err := s.FinishRun(ctx, id, "succeeded", "", "{}", usage, at); err != nil {
				t.Fatal(err)
			}
			run, err := s.LastRun(ctx, ref, "implement")
			if err != nil || run.Usage != usage {
				t.Fatalf("new usage after reopen: %+v, %v", run, err)
			}
		})
	}
}

func TestOpenConcurrentlyAddsCachedColumnOnce(t *testing.T) {
	for iteration := range 20 {
		t.Run(fmt.Sprintf("iteration-%d", iteration), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			_, dropErr := s.db.Exec("ALTER TABLE runs DROP COLUMN cached_input_tokens")
			closeErr := s.Close()
			if dropErr != nil || closeErr != nil {
				t.Fatalf("prepare older database: drop=%v, close=%v", dropErr, closeErr)
			}
			type result struct {
				store *Store
				err   error
			}
			start := make(chan struct{})
			results := make(chan result, 4)
			for range 4 {
				go func() {
					<-start
					s, err := Open(path)
					results <- result{s, err}
				}()
			}
			close(start)
			for range 4 {
				opened := <-results
				if opened.err != nil {
					t.Errorf("concurrent Open: %v", opened.err)
					continue
				}
				var count int
				err := opened.store.db.QueryRow("SELECT count(*) FROM pragma_table_info('runs') WHERE name = 'cached_input_tokens'").Scan(&count)
				if err != nil || count != 1 {
					t.Errorf("cached columns = %d, %v; want 1", count, err)
				}
				if err := opened.store.Close(); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestAddCachedColumnReportsOtherAlterErrors(t *testing.T) {
	s := newStore(t)
	if _, err := s.db.Exec("DROP TABLE runs"); err != nil {
		t.Fatal(err)
	}
	if err := addCachedColumn(s.db); err == nil || !strings.Contains(err.Error(), "add cached input column: ") || !strings.Contains(err.Error(), "no such table: runs") {
		t.Fatalf("missing table error = %v", err)
	}
}

func TestOpenPragmas(t *testing.T) {
	s := newStore(t)
	if s.db.Stats().MaxOpenConnections != 1 {
		t.Fatal("connection limit is not one")
	}
	// Force replacement connections to verify the pragmas are not just applied
	// to the first connection used for schema creation.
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

func TestGraphSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := addTasks(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	want := graph.Task{GoalID: "g", ID: "a", Title: "first", Spec: "a spec", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}, Seq: 5}
	if err != nil || !reflect.DeepEqual(task, want) {
		t.Fatalf("task = %+v, %v", task, err)
	}
	tasks, err := s.Tasks(ctx, "g")
	if err != nil || len(tasks) != 3 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	edges, err := s.Edges(ctx, "g")
	if err != nil || !reflect.DeepEqual(edges, []graph.Edge{{GoalID: "g", FromGoal: "g", From: "a", To: "b"}, {GoalID: "g", FromGoal: "g", From: "a", To: "goal-review"}, {GoalID: "g", FromGoal: "g", From: "b", To: "goal-review"}}) {
		t.Fatalf("edges: %+v %v", edges, err)
	}
	goals, err := s.Goals(ctx)
	if err != nil || !reflect.DeepEqual(goals, []graph.Goal{{ID: "g", Title: "goal", Spec: "spec", Seq: 5}}) {
		t.Fatalf("goals: %+v %v", goals, err)
	}
}

func newStore(t *testing.T) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func addTasks(t *testing.T, s *Store) graph.TaskRef {
	err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "goal", Spec: "spec"}, []graph.Task{
		{GoalID: "g", ID: "a", Title: "first", Spec: "a spec", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}},
		{GoalID: "g", ID: "b", Title: "second", Spec: "b spec", Status: graph.Pending},
	}, []graph.Edge{{GoalID: "g", From: "a", To: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

func TestAddGoalIsAtomic(t *testing.T) {
	for _, bad := range []graph.Task{
		{GoalID: "g", ID: "a", Status: graph.ReadyStatus},
		{GoalID: "absent", ID: "b", Status: graph.ReadyStatus},
	} {
		s := newStore(t)
		err := s.AddGoal(context.Background(), graph.Goal{ID: "g"}, []graph.Task{{GoalID: "g", ID: "a", Status: graph.ReadyStatus}, bad}, nil)
		if err == nil {
			t.Fatal("accepted invalid second task")
		}
		goals, err := s.Goals(context.Background())
		if err != nil || len(goals) != 0 {
			t.Fatalf("partial goal: %v, %v", goals, err)
		}
		tasks, err := s.Tasks(context.Background(), "g")
		if err != nil || len(tasks) != 0 {
			t.Fatalf("partial tasks: %v, %v", tasks, err)
		}
	}
	s := newStore(t)
	addTasks(t, s)
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "replacement"}, nil, nil); err == nil {
		t.Fatal("duplicate goal accepted")
	}
	goals, err := s.Goals(context.Background())
	if err != nil || len(goals) != 1 || goals[0].Title != "goal" {
		t.Fatalf("duplicate changed goal: %v %v", goals, err)
	}
}

func moveTask(t *testing.T, s *Store, ref graph.TaskRef, event graph.Event) graph.Task {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, event)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 5, 12, 0, 0, 0, time.FixedZone("KST", 9*3600))); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != tr.To || task.Attempt != tr.Attempt || task.BlockedReason != tr.Reason || task.MergedCommit != tr.MergedCommit {
		t.Fatalf("transition not stored: %+v, %+v", task, tr)
	}
	return task
}

func TestApplyTransitionIsTheOnlyWriter(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	before, _ := s.Task(ctx, ref)
	for _, tr := range []graph.Transition{
		{From: graph.ReadyStatus, To: graph.Done, MergedCommit: "bad"},
		{From: graph.Pending, To: graph.ReadyStatus},
		{From: graph.ReadyStatus, To: graph.Running, Attempt: 7},
	} {
		if err := s.ApplyTransition(ctx, ref, tr, time.Now()); err == nil {
			t.Fatalf("accepted %+v", tr)
		}
		after, err := s.Task(ctx, ref)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("invalid transition changed task: %+v %v", after, err)
		}
	}
	dependent := graph.TaskRef{GoalID: "g", ID: "b"}
	if err := s.ApplyTransition(ctx, dependent, graph.Transition{From: graph.Pending, To: graph.ReadyStatus}, time.Now()); err == nil {
		t.Fatal("accepted unfinished dependencies")
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	running, err := s.RunningTasks(ctx)
	if err != nil || len(running) != 1 || len(running[0].Touches) != 1 {
		t.Fatalf("running tasks: %+v %v", running, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.Reset})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "which?", MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.Answer})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "main checkout dirty", MaxAttempts: 3})
	moveTask(t, s, ref, graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc123"})
	moveTask(t, s, dependent, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	var stamp string
	if err := s.db.QueryRow("SELECT updated_at FROM tasks WHERE id='a'").Scan(&stamp); err != nil || stamp != "2026-10-05T03:00:00Z" {
		t.Fatalf("UTC timestamp: %s %v", stamp, err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	s := newStore(t)
	if err := s.AppendEvent(context.Background(), 999, "note", "{}", time.Now()); err == nil {
		t.Fatal("missing run accepted")
	}
}

func TestEventsAreAppendOnly(t *testing.T) {
	typ := reflect.TypeOf((*Store)(nil))
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if strings.Contains(name, "Event") && (strings.Contains(name, "Update") || strings.Contains(name, "Delete") || strings.Contains(name, "Remove")) {
			t.Fatalf("event mutation API: %s", name)
		}
	}
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := s.AppendEvent(ctx, id, "note", `{"text":"raw"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Events(ctx, id)
	if err != nil || len(events) != 100 {
		t.Fatalf("events: %d %v", len(events), err)
	}
	var seq int64
	for _, event := range events {
		if event.Seq <= seq || event.Payload != `{"text":"raw"}` {
			t.Fatalf("bad event: %+v", event)
		}
		seq = event.Seq
	}
}

func TestSchemaMatchesDesign(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "docs", "core", "design", "05-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("DESIGN section 5: want one file, got %v", paths)
	}
	doc, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "## 5. 저장소 (SQLite)")
	if !ok {
		t.Fatal("missing section 5")
	}
	section, _, _ = strings.Cut(section, "## 6.")
	_, sql, ok := strings.Cut(section, "```sql")
	if !ok {
		t.Fatal("missing SQL block")
	}
	sql, _, _ = strings.Cut(sql, "```")
	// Section 5 specifies the status indexes in prose, outside the table SQL block.
	sql += `
CREATE INDEX IF NOT EXISTS runs_task ON runs(goal_id, task_id);
CREATE INDEX IF NOT EXISTS events_run_kind ON events(run_id, kind);`
	data, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(strings.Fields(sql), " ") != strings.Join(strings.Fields(string(data)), " ") {
		t.Fatal("schema differs from DESIGN section 5")
	}
}
