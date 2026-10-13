package store

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing"
)

func TestBudgetGrantRejectsOtherBlocked(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	before := goalUpdateSnapshot(t, s)
	if err := s.GrantBudget(context.Background(), ref, "continue", "maestro"); !errors.Is(err, graph.ErrTransitionNotAllowed) || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("other blocked grant: %v", err)
	}
}

func TestGrantBudgetAtomic(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.BudgetExhausted, LimitReached: true, Reason: "tokens=5/5 duration=1m/1h", MaxAttempts: 3})
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	if err := s.GrantBudget(ctx, ref, "continue", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
		t.Fatal("grant without run changed state")
	}
	implement := actionRun(t, s, ref, "implement", graph.BudgetExhausted)
	maestro := actionRun(t, s, ref, "maestro", "")
	before = goalUpdateSnapshot(t, s)
	for _, trigger := range []string{`CREATE TRIGGER reject_grant BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT,'refused'); END`, `CREATE TRIGGER reject_grant BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'refused'); END`} {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := s.GrantBudget(ctx, ref, "continue", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
			t.Fatal("grant not atomic")
		}
		if _, err := s.db.Exec("DROP TRIGGER reject_grant"); err != nil {
			t.Fatal(err)
		}
	}
	for _, by := range []string{"human", "maestro"} {
		if err := s.GrantBudget(ctx, ref, "concrete progress", by); err != nil {
			t.Fatal(err)
		}
		task, err := s.Task(ctx, ref)
		if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 {
			t.Fatalf("task: %+v %v", task, err)
		}
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.BudgetExhausted, LimitReached: true, MaxAttempts: 3})
	}
	events, _ := s.Events(ctx, maestro)
	if len(events) != 0 {
		t.Fatal("grant on Maestro")
	}
	checkActionNote(t, s, implement, "budget_grant", map[string]any{"by": "maestro", "reason": "concrete progress"}, 2)
	checkInvalidBudgetGrant(t, s, ref)
}

func checkInvalidBudgetGrant(t *testing.T, s *Store, ref graph.TaskRef) {
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, input := range []struct{ reason, by string }{{"", "human"}, {"progress", "robot"}} {
		if err := s.GrantBudget(ctx, ref, input.reason, input.by); err == nil || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("invalid grant accepted: %+v", input)
		}
	}
}
