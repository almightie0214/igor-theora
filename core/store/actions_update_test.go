package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreUpdateRecordsAffectedTasks(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	ctx := context.Background()
	a := actionRun(t, s, ref, "prepare", "")
	bref := graph.TaskRef{GoalID: "g", ID: "b"}
	b := actionRun(t, s, bref, "prepare", "")
	data := strings.Replace(updateOriginal, "first spec", "new task spec", 1)
	if n, err := s.UpdateGoal(ctx, []byte(data), "maestro"); err != nil || n != 1 {
		t.Fatalf("task update: %d %v", n, err)
	}
	checkActionNote(t, s, a, "operator_action", map[string]any{"by": "maestro", "action": "update_goal"}, 1)
	events, err := s.Events(ctx, b)
	if err != nil || len(events) != 0 {
		t.Fatalf("unchanged task got a note: %+v %v", events, err)
	}
	data = strings.Replace(data, "goal spec", "new goal spec", 1)
	if n, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || n != 1 {
		t.Fatalf("goal update: %d %v", n, err)
	}
	checkActionNote(t, s, a, "operator_action", map[string]any{"by": "human", "action": "update_goal"}, 2)
	checkActionNote(t, s, b, "operator_action", map[string]any{"by": "human", "action": "update_goal"}, 1)
	before := goalUpdateSnapshot(t, s)
	if n, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || n != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("no-op left notes: %d %v", n, err)
	}
}

func TestStoreUpdateWithoutRunsChangesTaskRows(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	data := strings.Replace(updateOriginal, "first spec", "new task spec", 1)
	ctx := context.Background()
	if n, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || n != 1 {
		t.Fatalf("update without run: %d %v", n, err)
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Spec != "new task spec" {
		t.Fatalf("task row not updated: %+v %v", task, err)
	}
	var notes int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || notes != 0 {
		t.Fatalf("update without run left note: %d %v", notes, err)
	}
}

func TestStoreAnswerRequiresQuestionRunAndBlockedState(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	ctx := context.Background()
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose?", MaxAttempts: 1})
	before := goalUpdateSnapshot(t, s)
	if err := s.Answer(ctx, ref, "yes", "human"); err == nil || err.Error() != "needs_input task has no matching implement or merge run" || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("answer without run: %v", err)
	}
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	before = goalUpdateSnapshot(t, s)
	if err := s.Answer(ctx, ref, "yes", "human"); !errors.Is(err, graph.ErrTransitionNotAllowed) || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("answer without question: %v", err)
	}
	missing := graph.TaskRef{GoalID: "g", ID: "missing"}
	for _, err := range []error{s.Answer(ctx, missing, "yes", "human"), s.Retry(ctx, missing, "human")} {
		if !errors.Is(err, ErrTaskNotFound) {
			t.Fatalf("missing task: %v", err)
		}
	}
}
