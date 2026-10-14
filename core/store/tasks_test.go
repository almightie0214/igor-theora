package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskCompareColumn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTaskCompareStore(t)
	old, err := s.Task(ctx, graph.TaskRef{GoalID: "old", ID: "t"})
	if err != nil || old.Compare != "" {
		t.Fatal("old task", old, err)
	}
	const meta = ` { "pair": 1, "source": "g/t", "base": "abc", "arm": "a", "role": {"Model":"arm-a"} } `
	goal := graph.Goal{ID: "theora-compare-x", Title: "Compare", Spec: "s"}
	task := graph.Task{GoalID: goal.ID, ID: "p1-a", Title: "A", Spec: "s", Touches: []string{"core/"}, Status: graph.Pending, Compare: meta}
	if err := s.AddGoal(ctx, goal, []graph.Task{task}, nil); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: goal.ID, ID: task.ID}
	checkTaskCompareText(t, s, ref, meta)
	const update = `{"id":"theora-compare-x","title":"Compare updated","spec":"s","tasks":[{"id":"p1-a","title":"A updated","spec":"updated spec","touches":["core/"]}]}`
	if count, err := s.UpdateGoal(ctx, []byte(update), "human"); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	checkTaskCompareText(t, s, ref, meta)
	got, err := s.Task(ctx, ref)
	if err != nil || got.Spec != "updated spec" {
		t.Fatal("task update did not run", got, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.ReviewPassed, Commit: "candidate"})
	got, err = s.Task(ctx, ref)
	if err != nil || got.Status != graph.Done || got.MergedCommit != "candidate" || got.Compare != meta {
		t.Fatal("persisted review completion", got, err)
	}
}

// Build a pre-column database with an existing row, then run the actual Open path.
func newTaskCompareStore(t *testing.T) *Store {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	oldSchema := strings.Replace(schema, "  compare TEXT NOT NULL DEFAULT '',\n", "", 1)
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES('old','Old','s','2026-10-14T00:00:00Z');
		INSERT INTO tasks(goal_id,id,title,spec,status,created_at,updated_at) VALUES('old','t','T','s','pending','2026-10-14T00:00:00Z','2026-10-14T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if found, err := columnExists(db, "tasks", "compare"); err != nil || found {
		t.Fatal("fixture must lack compare", found, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	found, err := columnExists(s.db, "tasks", "compare")
	if err != nil || !found {
		t.Fatal("missing compare", found, err)
	}
	return s
}

func checkTaskCompareText(t *testing.T, s *Store, ref graph.TaskRef, want string) {
	ctx := context.Background()
	got, err := s.Task(ctx, ref)
	if err != nil || got.Compare != want {
		t.Fatalf("Task compare = %q, %v; want %q", got.Compare, err, want)
	}
	tasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil || len(tasks) != 1 {
		t.Fatal(tasks, err)
	}
	if tasks[0].Compare != want {
		t.Fatalf("Tasks compare = %q; want %q", tasks[0].Compare, want)
	}
}
