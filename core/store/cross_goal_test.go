package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func addGoalText(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func TestAddGoalRejectsUnregisteredDependency(t *testing.T) {
	for _, dep := range []string{"absent/t1", "a/absent", "theora-briefer/brief", "theora-briefer/briefer", "theora-babysitter/babysitter"} {
		t.Run(dep, func(t *testing.T) {
			s := newStore(t)
			addGoalText(t, s, `{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"T1","spec":"T1","touches":["core/store/"]}]}`)
			data := fmt.Sprintf(`{"id":"b","title":"B","spec":"B","tasks":[{"id":"t2","title":"T2","spec":"T2","touches":["core/store/"],"deps":[%q]}]}`, dep)
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
			if err != nil {
				t.Fatal(err)
			}
			err = s.AddGoal(context.Background(), goal, tasks, edges)
			var se *graph.SpecError
			if !errors.As(err, &se) || se.Rule != "missing_dependency" || se.Path != "$.tasks[0].deps[0]" || se.Detail != dep+" is not registered" {
				t.Fatalf("error: %v", err)
			}
			for _, table := range []string{"goals", "tasks", "task_edges"} {
				column := "goal_id"
				if table == "goals" {
					column = "id"
				}
				var count int
				if err := s.db.QueryRow("SELECT count(*) FROM " + table + " WHERE " + column + "='b'").Scan(&count); err != nil || count != 0 {
					t.Fatalf("partial %s: %d %v", table, count, err)
				}
			}
		})
	}
}

func TestCrossGoalEdgeRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	addGoalText(t, s, `{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"First","spec":"First","touches":["core/store/"]}]}`)
	data := `{"id":"b","title":"B","spec":"B","tasks":[{"id":"t2","title":"Second","spec":"Second","touches":["core/store/"],"deps":["a/t1"]}]}`
	addGoalText(t, s, data)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// An incoming edge must not count as a change to A's own dependencies.
	if _, err := s.UpdateGoal(ctx, []byte(`{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"First","spec":"First","touches":["core/store/"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	for _, goal := range []string{"a", "b"} {
		edges, err := s.Edges(ctx, goal)
		if err != nil || !reflect.DeepEqual(edges, []graph.Edge{{GoalID: "b", FromGoal: "a", From: "t1", To: "t2"}}) {
			t.Fatalf("%s edges=%+v err=%v", goal, edges, err)
		}
	}
	if _, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateGoal(ctx, []byte(strings.Replace(data, `"a/t1"`, "", 1)), "human")
	var se *graph.SpecError
	if !errors.As(err, &se) || se.Rule != "deps_changed" {
		t.Fatalf("deps removal: %v", err)
	}
	checkCrossGoalTransitions(t, s)
}

func checkCrossGoalTransitions(t *testing.T, s *Store) {
	ctx := context.Background()
	a, b := graph.TaskRef{GoalID: "a", ID: "t1"}, graph.TaskRef{GoalID: "b", ID: "t2"}
	assertCrossGoalPending(t, s, b)
	for _, done := range []bool{false, true} {
		if done {
			changeTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
			changeTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "commit-a"})
		}
		if got, err := s.DependenciesDone(ctx, b); err != nil || got != done {
			t.Fatalf("dependencies=%v err=%v want=%v", got, err, done)
		}
		if _, err := s.CloseGoal(ctx, "b", "pause", "human"); err != nil {
			t.Fatal(err)
		}
		if err := s.Retry(ctx, b, "human"); err != nil {
			t.Fatal(err)
		}
		task, err := s.Task(ctx, b)
		want := graph.Pending
		if done {
			want = graph.ReadyStatus
		}
		if err != nil || task.Status != want {
			t.Fatalf("retry=%+v err=%v", task, err)
		}
	}
}

func assertCrossGoalPending(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(ctx, ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); !errors.Is(err, graph.ErrTransitionNotAllowed) {
		t.Fatalf("unsatisfied dependency transition: %v", err)
	}
}

func changeTask(t *testing.T, s *Store, ref graph.TaskRef, event graph.Event) {
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, event)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(context.Background(), ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

func TestCrossGoalPrerequisiteWaits(t *testing.T) {
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprint(linked), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			base := strings.NewReplacer(`"id":"g"`, `"id":"a"`, `"a"`, `"t1"`, `"b"`, `"t2"`).Replace(updateOriginal)
			addGoalText(t, s, base)
			if _, err := s.CloseGoal(ctx, "a", "needs prior work", "human"); err != nil {
				t.Fatal(err)
			}
			// Keep the Goal open while its blocked Task waits for new work.
			if err := s.Retry(ctx, graph.TaskRef{GoalID: "a", ID: "goal-review"}, "human"); err != nil {
				t.Fatal(err)
			}
			t1, t2 := graph.TaskRef{GoalID: "a", ID: "t1"}, graph.TaskRef{GoalID: "a", ID: "t2"}
			if err := s.Retry(ctx, t1, "human"); err != nil {
				t.Fatal(err)
			}
			moveTask(t, s, t1, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, t1, graph.Event{Kind: graph.AttemptMerged, Commit: "t1-commit"})
			dep := ""
			if linked {
				dep = `,"deps":["a/t1"]`
			}
			addGoalText(t, s, `{"id":"b","title":"B","spec":"spec","tasks":[{"id":"p","title":"prior work","spec":"spec","touches":["docs/p"]`+dep+`}]}`)
			before, err := s.Task(ctx, t2)
			if err != nil {
				t.Fatal(err)
			}
			run := actionRun(t, s, t2, "implement", "")
			data := strings.Replace(base, `"deps":["t1"]`, `"deps":["t1","b/p"]`, 1)
			if count, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || count != 1 {
				t.Fatalf("cross prerequisite: count=%d err=%v", count, err)
			}
			after, err := s.Task(ctx, t2)
			if err != nil || before.Status != graph.Blocked || !reflect.DeepEqual(before, after) {
				t.Fatalf("blocked task changed: before=%+v after=%+v err=%v", before, after, err)
			}
			checkPrerequisiteAction(t, s, run, "b/p")
			if err := s.Retry(ctx, t2, "human"); err != nil {
				t.Fatal(err)
			}
			after, err = s.Task(ctx, t2)
			if err != nil || after.Status != graph.Pending {
				t.Fatalf("retry must wait: %+v %v", after, err)
			}
			checkPrerequisiteReady(t, s, t2, false)
			p := graph.TaskRef{GoalID: "b", ID: "p"}
			if linked {
				moveTask(t, s, p, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			}
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptMerged, Commit: "p-commit"})
			checkPrerequisiteReady(t, s, t2, true)
		})
	}
}

func TestCrossGoalPrerequisiteCycles(t *testing.T) {
	// Both a and b are pending, so either may receive a new prerequisite.
	base := `{"id":"a","title":"A","spec":"spec","tasks":[{"id":"root","title":"root","spec":"spec","touches":["src/root"]},{"id":"a","title":"a","spec":"spec","touches":["src/a"],"deps":["root"]},{"id":"b","title":"b","spec":"spec","touches":["src/b"],"deps":["root"]},{"id":"goal-review","title":"review","spec":"spec","touches":["src/"],"deps":["root","a","b"]}]}`
	for _, kind := range []string{"cross_edge", "local_edge", "joint_edges"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			addGoalText(t, s, base)
			dep := "a/b"
			if kind == "local_edge" {
				dep = "a/a"
			}
			addGoalText(t, s, `{"id":"b","title":"B","spec":"spec","tasks":[{"id":"x","title":"x","spec":"spec","touches":["other/x"],"deps":["`+dep+`"]}]}`)
			data := strings.Replace(base, `"touches":["src/b"],"deps":["root"]`, `"touches":["src/b"],"deps":["root","b/x"]`, 1)
			if kind == "local_edge" {
				// Store A/a -> B/x -> A/b, then close it with A/b -> A/a.
				if _, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil {
					t.Fatal(err)
				}
				data = strings.Replace(data, `"touches":["src/a"],"deps":["root"]`, `"touches":["src/a"],"deps":["root","b"]`, 1)
			}
			if kind == "joint_edges" {
				// Both B/x -> n and n -> A/b must be written before the check.
				data = strings.Replace(base, `"touches":["src/b"],"deps":["root"]`, `"touches":["src/b"],"deps":["root","n"]`, 1)
				data = addUpdateTask(data, `{"id":"n","title":"n","spec":"spec","touches":["src/n"],"deps":["b/x"]}`)
			}
			data = strings.Replace(data, `"title":"A"`, `"title":"changed"`, 1)
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || invalid.Rule != "cycle" || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject %s atomically as cycle: count=%d err=%v", kind, count, err)
			}
		})
	}
}

func TestTaskEdgesRebuiltOnOldDB(t *testing.T) {
	for _, concurrent := range []bool{false, true} {
		t.Run(fmt.Sprint(concurrent), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db.sqlite3")
			seedOldEdges(t, path)
			if !concurrent {
				s, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				assertEdgesRebuilt(t, s)
				return
			}
			type result struct {
				s   *Store
				err error
			}
			start := make(chan struct{})
			results := make(chan result, 2)
			for range 2 {
				go func() { <-start; s, err := Open(path); results <- result{s, err} }()
			}
			close(start)
			for range 2 {
				r := <-results
				if r.err != nil {
					t.Error(r.err)
					continue
				}
				defer r.s.Close()
				assertEdgesRebuilt(t, r.s)
			}
		})
	}
}

func seedOldEdges(t *testing.T, path string) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	definition := strings.Replace(schema, `  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),`, `  goal_id TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_task, to_task),
  FOREIGN KEY (goal_id, from_task) REFERENCES tasks(goal_id, id),`, 1)
	if definition == schema {
		t.Fatal("old definition not constructed")
	}
	if _, err := db.Exec(definition); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO goals(id,title,spec,created_at) VALUES('g','G','G','2026-01-01T00:00:00Z')`,
		`INSERT INTO tasks(goal_id,id,title,spec,status,created_at,updated_at) VALUES('g','a','A','A','ready','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),('g','b','B','B','pending','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),('g','c','C','C','pending','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO task_edges(goal_id,from_task,to_task) VALUES('g','a','b'),('g','b','c')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

func assertEdgesRebuilt(t *testing.T, s *Store) {
	edges, err := s.Edges(context.Background(), "g")
	if err != nil || !reflect.DeepEqual(edges, []graph.Edge{{GoalID: "g", FromGoal: "g", From: "a", To: "b"}, {GoalID: "g", FromGoal: "g", From: "b", To: "c"}}) {
		t.Fatalf("edges=%+v err=%v", edges, err)
	}
	var foreignKeys, sourceKeys, primaryKeys int
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		t.Fatalf("foreign keys=%d %v", foreignKeys, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_list('task_edges') a JOIN pragma_foreign_key_list('task_edges') b ON a.id=b.id
		WHERE a."from"='from_goal' AND a."to"='goal_id' AND a."table"='tasks' AND b."from"='from_task' AND b."to"='id'`).Scan(&sourceKeys); err != nil || sourceKeys != 1 {
		t.Fatalf("source key=%d %v", sourceKeys, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('task_edges') WHERE pk>0`).Scan(&primaryKeys); err != nil || primaryKeys != 4 {
		t.Fatalf("primary key=%d %v", primaryKeys, err)
	}
	if _, err := s.db.Exec(`INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('g','absent','a','a')`); err == nil {
		t.Fatal("foreign key accepted absent source")
	}
}
