package store

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"strings"
	"testing"
)

func TestTaskActions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StoreWritesRecordBy", checkStoreWritesRecordBy},
		{"StoreAnswerIsOneTransaction", checkStoreAnswerIsOneTransaction},
		{"StoreActionsRejectInvalidArguments", checkStoreActionsRejectInvalidArguments},
		{"StoreActionsRollBackNoteFailure", checkStoreActionsRollBackNoteFailure},
		{"GrantBudgetAtomic", checkGrantBudgetAtomic},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkStoreWritesRecordBy(t *testing.T) {
	for _, by := range []string{"human", "maestro"} {
		t.Run(by, func(t *testing.T) {
			s := newStore(t)
			ref, answerRun := askedTask(t, s)
			ctx := context.Background()
			if err := s.Answer(ctx, ref, "Option A", by); err != nil {
				t.Fatal(err)
			}
			checkActionNote(t, s, answerRun, "operator_answer", map[string]any{"by": by}, 1)
			latest := actionRun(t, s, ref, "gate", graph.GateFailed)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
			if err := s.Retry(ctx, ref, by); err != nil {
				t.Fatal(err)
			}
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "retry"}, 1)
			if n, err := s.CloseGoal(ctx, "g", "replaced", by); err != nil || n != 3 {
				t.Fatalf("close: %d %v", n, err)
			}
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "close_goal", "reason": "replaced"}, 2)
			// Keep one unexecuted Task open while editing the Goal card.
			if err := s.Retry(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, by); err != nil {
				t.Fatal(err)
			}
			data := strings.Replace(updateOriginal, "goal spec", "changed goal", 1)
			if n, err := s.UpdateGoal(ctx, []byte(data), by); err != nil || n != 1 {
				t.Fatalf("update: %d %v", n, err)
			}
			moveTask(t, s, graph.TaskRef{GoalID: "g", ID: "b"}, graph.Event{Kind: graph.Close, Reason: "replaced"})
			checkActionNote(t, s, latest, "operator_action", map[string]any{"by": by, "action": "update_goal"}, 3)
			events, err := s.Events(ctx, latest)
			if err != nil || !strings.Contains(events[2].Payload, `"changed":{"goal":{"spec":"changed goal","title":"goal"}}`) {
				t.Fatalf("update changed data: %+v %v", events, err)
			}
			checkActionNote(t, s, answerRun, "operator_answer", map[string]any{"by": by}, 1)
			t.Run("tasks without runs", func(t *testing.T) {
				tasks, err := s.Tasks(ctx, "g")
				if err != nil || tasks[0].Attempt != 0 || tasks[1].Status != graph.Blocked {
					t.Fatalf("tasks: %+v %v", tasks, err)
				}
				if err := s.Retry(ctx, graph.TaskRef{GoalID: "g", ID: "b"}, by); err != nil {
					t.Fatal(err)
				}
				task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "b"})
				if err != nil || task.Status != graph.Pending || task.Attempt != 0 {
					t.Fatalf("retry without run: %+v %v", task, err)
				}
				var notes int
				if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 4 {
					t.Fatalf("tasks without runs must not get notes: %d %v", notes, err)
				}
			})
		})
	}
}

func checkStoreAnswerIsOneTransaction(t *testing.T) {
	s := newStore(t)
	ref, first := askedTask(t, s)
	latest := actionRun(t, s, ref, "implement", graph.NeedsInput)
	other := actionRun(t, s, ref, "implement", graph.GateFailed)
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, trigger := range []string{
		`CREATE TRIGGER reject_answer BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT,'transition refused'); END`,
		`CREATE TRIGGER reject_answer BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note refused'); END`,
	} {
		if _, err := s.db.Exec(trigger); err != nil {
			t.Fatal(err)
		}
		if err := s.Answer(ctx, ref, "Option A", "human"); err == nil || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("answer was not atomic: %v", err)
		}
		if _, err := s.db.Exec("DROP TRIGGER reject_answer"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Answer(ctx, ref, "Option A", "human"); err != nil {
		t.Fatal(err)
	}
	t.Run("successful transition", func(t *testing.T) {
		task, err := s.Task(ctx, ref)
		if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 1 || task.BlockedReason != "" {
			t.Fatalf("answer transition: %+v %v", task, err)
		}
	})
	checkActionNote(t, s, latest, "operator_answer", map[string]any{"Question": "Choose?", "Answer": "Option A", "by": "human"}, 1)
	for _, id := range []int64{first, other} {
		events, err := s.Events(ctx, id)
		if err != nil || len(events) != 0 {
			t.Fatalf("wrong answer run: %+v %v", events, err)
		}
	}
	before = goalUpdateSnapshot(t, s)
	if err := s.Answer(ctx, ref, "Option B", "human"); !errors.Is(err, graph.ErrTransitionNotAllowed) || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("refused answer changed note or task: %v", err)
	}
}

func checkStoreActionsRejectInvalidArguments(t *testing.T) {
	s := newStore(t)
	ref, _ := askedTask(t, s)
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	for _, by := range []string{"", "worker", " human"} {
		calls := []error{s.Answer(ctx, ref, "yes", by), s.Retry(ctx, ref, by)}
		_, closeErr := s.CloseGoal(ctx, "g", "why", by)
		_, updateErr := s.UpdateGoal(ctx, []byte(updateOriginal), by)
		calls = append(calls, closeErr, updateErr)
		for _, err := range calls {
			if !errors.Is(err, ErrInvalidBy) {
				t.Fatalf("invalid by %q: %v", by, err)
			}
		}
	}
	for _, text := range []string{"", " \t\n"} {
		if err := s.Answer(ctx, ref, text, "human"); !errors.Is(err, ErrAnswerEmpty) {
			t.Fatalf("empty answer: %v", err)
		}
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("invalid arguments changed data")
	}
}

func checkStoreActionsRollBackNoteFailure(t *testing.T) {
	for _, action := range []string{"retry", "close", "update"} {
		t.Run(action, func(t *testing.T) {
			s := newStore(t)
			ref, _ := askedTask(t, s)
			if _, err := s.db.Exec(`CREATE TRIGGER reject_note BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'note refused'); END`); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			ctx := context.Background()
			var err error
			switch action {
			case "retry":
				err = s.Retry(ctx, ref, "human")
			case "close":
				_, err = s.CloseGoal(ctx, "g", "why", "human")
			case "update":
				data := strings.NewReplacer("goal spec", "new goal", "first spec", "new task").Replace(updateOriginal)
				_, err = s.UpdateGoal(ctx, []byte(data), "human")
			}
			if err == nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("note failure partially applied: %v", err)
			}
		})
	}
}

func checkGrantBudgetAtomic(t *testing.T) {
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
