package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func actionRun(t *testing.T, s *Store, ref graph.TaskRef, stage string, failure graph.Failure) int64 {
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	status := "succeeded"
	if failure != "" {
		status = "failed"
	}
	if err := s.FinishRun(ctx, id, status, failure, `{}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	return id
}

func askedTask(t *testing.T, s *Store) (graph.TaskRef, int64) {
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := actionRun(t, s, ref, "implement", graph.NeedsInput)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose?", MaxAttempts: 1})
	return ref, id
}

func TestStoreAnswerIsOneTransaction(t *testing.T) {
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

func checkActionNote(t *testing.T, s *Store, runID int64, key string, want map[string]any, count int) {
	events, err := s.Events(context.Background(), runID)
	if err != nil || len(events) != count {
		t.Fatalf("notes: %+v %v, want %d", events, err, count)
	}
	var payload map[string]map[string]any
	event := events[len(events)-1]
	if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil || event.Kind != "note" {
		t.Fatalf("note schema: %+v %v", event, err)
	}
	for field, value := range want {
		if payload[key][field] != value {
			t.Fatalf("note %s: %s, want %v", field, event.Payload, value)
		}
	}
}

func TestStoreWritesRecordBy(t *testing.T) {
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

func TestStoreCloseGoalRefusesRunning(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	ctx := context.Background()
	a := actionRun(t, s, ref, "prepare", "")
	bref := graph.TaskRef{GoalID: "g", ID: "b"}
	b := actionRun(t, s, bref, "prepare", "")
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	before := goalUpdateSnapshot(t, s)
	if n, err := s.CloseGoal(ctx, "g", "replaced", "human"); n != 0 || !errors.Is(err, ErrGoalHasRunningTask) || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("running close changed data: %d %v", n, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.Reset})
	if n, err := s.CloseGoal(ctx, "g", "replaced", "human"); n != 3 || err != nil {
		t.Fatalf("close: %d %v", n, err)
	}
	for _, id := range []int64{a, b} {
		checkActionNote(t, s, id, "operator_action", map[string]any{"by": "human", "action": "close_goal", "reason": "replaced"}, 1)
	}
}

func TestStoreActionsRejectInvalidArguments(t *testing.T) {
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

func TestStoreActionsRollBackNoteFailure(t *testing.T) {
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
