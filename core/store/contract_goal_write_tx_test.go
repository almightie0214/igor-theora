package store

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalWriteTx(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	checkAddGoalTxRollback(t, s, ctx)
	checkUpdateGoalTxRollback(t, s, ctx)
}

func checkAddGoalTxRollback(t *testing.T, s *Store, ctx context.Context) {
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(`{"title":"rolled back","spec":"spec","tasks":[{"title":"T1","spec":"S","touches":["core/store/"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := AddGoalTx(ctx, tx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []struct{ name, column string }{{"goals", "id"}, {"tasks", "goal_id"}, {"task_edges", "goal_id"}} {
		var count int
		designError(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table.name+" WHERE "+table.column+"='G-1'").Scan(&count), nil)
		if count != 0 {
			t.Fatalf("%s kept %d rolled back rows", table.name, count)
		}
	}
}

func checkUpdateGoalTxRollback(t *testing.T, s *Store, ctx context.Context) {
	addGoalText(t, s, `{"title":"kept","spec":"spec","tasks":[{"title":"T1","spec":"S","touches":["core/store/"]}]}`)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"id":"G-1","goal":{"title":"changed"},"update":[{"id":"T-1","title":"changed"}]}`)
	if _, err := UpdateGoalTx(ctx, tx, data, "human"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	goal, err := s.Goal(ctx, "G-1")
	if err != nil || goal.Title != "kept" {
		t.Fatalf("goal = %+v, %v", goal, err)
	}
	tasks, err := s.Tasks(ctx, "G-1")
	if err != nil || len(tasks) != 1 || tasks[0].Title != "T1" {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	if goal, err = s.Goal(ctx, "G-1"); err != nil || goal.Title != "changed" {
		t.Fatalf("committed goal = %+v, %v", goal, err)
	}
}
