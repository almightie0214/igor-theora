package store

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGoalClose(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"GoalClosePausedTasks", checkGoalClosePausedTasks},
		{"GoalClosePausedRefusesRunning", checkGoalClosePausedRefusesRunning},
		{"GoalCloseRollsBackWriteFailure", checkGoalCloseRollsBackWriteFailure},
		{"GoalCloseRefusesOpenGoalReview", checkGoalCloseRefusesOpenGoalReview},
		{"GoalCloseAllowsDoneRun", checkGoalCloseAllowsDoneRun},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkGoalClosePausedTasks(t *testing.T) {
	s := newClosePausedStore(t)
	ctx := context.Background()
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other := goalUpdateSnapshotForClose(t, s)
	selection := closeExecutionStates(t, s)
	// Keep the actual pre-close run/event inputs, not reconstructed expectations.
	checks := make([]func(), 0, len(before))
	for _, task := range before {
		checks = append(checks, closeHistoryCheck(t, s, task))
	}
	count, err := s.CloseGoal(ctx, "g", "replaced", "human")
	if err != nil || count != 5 {
		t.Fatalf("close paused: count=%d err=%v", count, err)
	}
	after, err := s.Tasks(ctx, "g")
	if err != nil || graph.GoalStatus(after) != "closed" || len(after) != len(before) {
		t.Fatal(after, err)
	}
	checkClosedTasks(t, before, after)
	for _, check := range checks {
		check()
	}
	next, err := s.ExecutionControl(ctx)
	if err != nil || next != control || !reflect.DeepEqual(selection, closeExecutionStates(t, s)) || !reflect.DeepEqual(other, goalUpdateSnapshotForClose(t, s)) {
		t.Fatal("close changed execution control, selection, order, or other Goal", next, err)
	}
}

func checkGoalClosePausedRefusesRunning(t *testing.T) {
	s := newClosePausedStore(t)
	if _, err := s.db.Exec("UPDATE tasks SET status='running',attempt=1 WHERE goal_id='g' AND id='c'"); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	selection := closeExecutionStates(t, s)
	control, err := s.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.CloseGoal(context.Background(), "g", "replaced", "human")
	if count != 0 || !errors.Is(err, ErrGoalHasRunningTask) || before != goalUpdateSnapshot(t, s) || !reflect.DeepEqual(selection, closeExecutionStates(t, s)) {
		t.Fatalf("running close changed Tasks/notes/selection: %d %v", count, err)
	}
	after, err := s.ExecutionControl(context.Background())
	if err != nil || after != control {
		t.Fatal(after, err)
	}
}

func checkGoalCloseRollsBackWriteFailure(t *testing.T) {
	s := newClosePausedStore(t)
	ctx := context.Background()
	before := goalUpdateSnapshot(t, s)
	// The trigger proves a's paused transition AND note ran before b failed.
	_, err := s.db.Exec(`CREATE TRIGGER reject_close BEFORE UPDATE ON tasks WHEN NEW.id='b'
		BEGIN SELECT RAISE(ABORT, 'close write failed') WHERE
		(SELECT status FROM tasks WHERE goal_id='g' AND id='a')='blocked' AND
		EXISTS(SELECT 1 FROM events WHERE payload LIKE '%close_goal%'); END`)
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.CloseGoal(ctx, "g", "replaced", "human")
	if err == nil || !strings.Contains(err.Error(), "close write failed") || count != 0 {
		t.Fatalf("write failure: count=%d err=%v", count, err)
	}
	if after := goalUpdateSnapshot(t, s); before != after {
		t.Fatalf("Task/note write was not rolled back: %s", after)
	}
}

func newOpenGoalReviewCloseStore(t *testing.T) (*Store, int64, time.Time) {
	t.Helper()
	s, _ := newExecutionStore(t)
	ctx := t.Context()
	addExecutionGoal(t, s, "g", "a", "b")
	if _, err := s.db.Exec(`UPDATE tasks SET status='done',attempt=1,merged_commit='merged' WHERE goal_id='g' AND id<>'goal-review';
		UPDATE tasks SET status='ready' WHERE goal_id='g' AND id='goal-review'`); err != nil {
		t.Fatal(err)
	}
	executionCommand(t, s, 0, "goal", "start", "g")
	at := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	id, _, err := s.StartGoalReviewRun(ctx, "g", "goal-review", DesignHash(""), at)
	if err != nil || id == 0 {
		t.Fatalf("start Goal review: %d %v", id, err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"history":"keep"}`, at); err != nil {
		t.Fatal(err)
	}
	return s, id, at
}

func checkGoalCloseRefusesOpenGoalReview(t *testing.T) {
	s, id, at := newOpenGoalReviewCloseStore(t)
	ctx := t.Context()
	before := goalUpdateSnapshot(t, s)
	count, err := s.CloseGoal(ctx, "g", "replaced", "human")
	if count != 0 || !errors.Is(err, ErrGoalHasRunningTask) || !strings.Contains(err.Error(), "goal-review") || !strings.Contains(err.Error(), fmt.Sprintf("run %d", id)) {
		t.Fatalf("close with open Goal review: count=%d err=%v", count, err)
	}
	if before != goalUpdateSnapshot(t, s) {
		t.Fatal("refused close changed Task, run or action records")
	}
	if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, "", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	count, err = s.CloseGoal(ctx, "g", "replaced", "human")
	if err != nil || count != 1 {
		t.Fatalf("close after Goal review ended: count=%d err=%v", count, err)
	}
	before = goalUpdateSnapshot(t, s)
	id, _, err = s.StartGoalReviewRun(ctx, "g", "goal-review", DesignHash(""), at.Add(2*time.Minute))
	if err != nil || id != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("closed Task started Goal review: %d %v", id, err)
	}
}

func checkGoalCloseAllowsDoneRun(t *testing.T) {
	s := newClosePausedStore(t)
	ctx := t.Context()
	at := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "e", Attempt: 1, Stage: "grade", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "e"})
	if err != nil {
		t.Fatal(err)
	}
	check := closeHistoryCheck(t, s, task)
	count, err := s.CloseGoal(ctx, "g", "replaced", "human")
	if err != nil || count != 5 {
		t.Fatalf("close with done Task run %d: count=%d err=%v", id, count, err)
	}
	after, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "e"})
	if err != nil || !reflect.DeepEqual(task, after) {
		t.Fatal("close changed done Task", after, err)
	}
	check()
}

func newClosePausedStore(t *testing.T) *Store {
	s, _ := newExecutionStore(t)
	addExecutionGoal(t, s, "g", "a", "b", "c", "d", "e")
	addExecutionGoal(t, s, "other", "t")
	generation := executionCommand(t, s, 0, "goal", "start", "g")
	generation = executionCommand(t, s, generation, "goal", "start", "other")
	executionCommand(t, s, generation, "task", "stop", "g/a")
	_, err := s.db.Exec(`UPDATE tasks SET status='paused',attempt=3 WHERE goal_id='g' AND id='a';
		UPDATE tasks SET status='ready' WHERE goal_id='g' AND id='c';
		UPDATE tasks SET status='blocked',attempt=2,blocked_reason='gate_failed' WHERE goal_id='g' AND id='d';
		UPDATE tasks SET status='done',attempt=1,merged_commit='merged' WHERE goal_id='g' AND id='e';
		UPDATE tasks SET status='paused' WHERE goal_id='g' AND id='goal-review'`)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "a", "e", "goal-review"} {
		attempt := 3
		if id == "e" {
			attempt = 1
		}
		var run int64
		if id == "goal-review" {
			err = s.db.QueryRow(`INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at)
				VALUES('g','goal-review',0,0,'goal_review','running',?) RETURNING id`, timestamp(at)).Scan(&run)
		} else {
			run, err = s.StartRun(context.Background(), Run{GoalID: "g", TaskID: id, Attempt: attempt, Round: 1, Stage: "implement", StartedAt: at, Worktree: "saved-tree", BaseCommit: "base", CandidateCommit: "candidate"})
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(context.Background(), run, "note", `{"history":"keep"}`, at); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(context.Background(), run, "failed", graph.Interrupted, `{"saved":true}`, at); err != nil {
			t.Fatal(err)
		}
	}
	control, err := s.ExecutionControl(context.Background())
	if err != nil || control.AutoStart || control.Generation == 0 {
		t.Fatal(control, err)
	}
	return s
}

func closeExecutionStates(t *testing.T, s *Store) []TaskExecution {
	var states []TaskExecution
	for _, goal := range []string{"g", "other"} {
		tasks, err := s.Tasks(context.Background(), goal)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			states = append(states, executionState(t, s, goal, task.ID))
		}
	}
	return states
}

func goalUpdateSnapshotForClose(t *testing.T, s *Store) []graph.Task {
	tasks, err := s.Tasks(context.Background(), "other")
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

func checkClosedTasks(t *testing.T, before, after []graph.Task) {
	for i, task := range before {
		if task.Status != graph.Done {
			task.Status, task.BlockedReason, task.PauseReason = graph.Blocked, "closed: replaced", ""
		}
		if !reflect.DeepEqual(task, after[i]) {
			t.Fatalf("task changed unexpectedly: %+v want %+v", after[i], task)
		}
	}
}

func closeHistoryCheck(t *testing.T, s *Store, task graph.Task) func() {
	ctx := context.Background()
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	events := make(map[int64][]Event)
	for _, run := range runs {
		events[run.ID], err = s.Events(ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		after, err := s.Runs(ctx, ref, nil)
		if err != nil || !reflect.DeepEqual(runs, after) {
			t.Fatal("run/worktree history changed", after, err)
		}
		for i, run := range runs {
			got, err := s.Events(ctx, run.ID)
			want := events[run.ID]
			if err != nil || len(got) < len(want) || !reflect.DeepEqual(want, got[:len(want)]) {
				t.Fatal("event history changed", got, err)
			}
			if i == len(runs)-1 && task.Status != graph.Done {
				checkActionNote(t, s, run.ID, "operator_action", map[string]any{"by": "human", "action": "close_goal", "reason": "replaced"}, len(want)+1)
			} else if len(got) != len(want) {
				t.Fatal("note added to done Task or old run", got)
			}
		}
	}
}
