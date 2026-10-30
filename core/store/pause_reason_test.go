package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskPauseReason(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ReadOnlyWithoutColumn", checkPauseReadOnly},
		{"ConcurrentOpen", checkPauseOpen},
		{"InstallRollback", checkPauseInstallRollback},
		{"OldSelectionAndAnswer", checkPauseAnswerRace},
		{"OldStateWriter", checkPauseOldState},
	} {
		t.Run(tc.name, tc.run)
	}
}

func oldPauseStore(t *testing.T) (*Store, string, graph.TaskRef) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	for _, query := range []string{
		"DROP TRIGGER task_pause_stop", "DROP TRIGGER task_pause_state", "DROP TRIGGER task_pause_insert",
		"ALTER TABLE tasks DROP COLUMN pause_reason",
		"UPDATE tasks SET status='paused',attempt=2 WHERE goal_id='g' AND id='a'",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	return s, path, ref
}

func checkPauseReadOnly(t *testing.T) {
	s, path, ref := oldPauseStore(t)
	ctx := context.Background()
	var before, after int
	if err := s.db.QueryRow("PRAGMA schema_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	r, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	checkPauseReads(t, r, ref, graph.UserStop)
	if found, err := columnExists(s.db, "tasks", "pause_reason"); err != nil || found {
		t.Fatal("read installed column", found, err)
	}
	if err := s.db.QueryRow("PRAGMA schema_version").Scan(&after); err != nil || before != after {
		t.Fatal("read changed schema", before, after, err)
	}
	if _, err := r.db.ExecContext(ctx, "UPDATE tasks SET attempt=3"); err == nil {
		t.Fatal("read-only write accepted")
	}
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	executionCommand(t, writer, 0, "task", "start", "g/a")
	moveTask(t, writer, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	moveTask(t, writer, ref, graph.Event{Kind: graph.AnswerWaitExpired})
	checkPauseReads(t, r, ref, graph.AnswerWait)
}

func checkPauseReads(t *testing.T, s *Store, ref graph.TaskRef, reason string) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil || task.PauseReason != reason || task.Status != graph.Paused || task.Attempt != 2 {
		t.Fatal(task, err)
	}
	bySeq, err := s.TaskBySeq(ctx, task.Seq)
	if err != nil || !reflect.DeepEqual(bySeq, task) {
		t.Fatal(bySeq, err)
	}
	tasks, err := s.Tasks(ctx, ref.GoalID)
	if err != nil || len(tasks) == 0 || !reflect.DeepEqual(tasks[0], task) {
		t.Fatal(tasks, err)
	}
	board, err := s.ConsoleTasks(ctx, true)
	if err != nil || len(board) == 0 || !reflect.DeepEqual(board[0].Task, task) || board[1].PauseReason != "" {
		t.Fatal(board, err)
	}
}

func checkPauseOpen(t *testing.T) {
	s, path, ref := oldPauseStore(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			other, err := Open(path)
			if err == nil {
				err = other.Close()
			}
			results <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	checkPauseReads(t, s, ref, graph.UserStop)
	var reason string
	if err := s.db.QueryRow("SELECT pause_reason FROM tasks WHERE goal_id='g' AND id='a'").Scan(&reason); err != nil || reason != graph.UserStop {
		t.Fatal("missing durable fill", reason, err)
	}
	if _, err := s.db.Exec("UPDATE tasks SET pause_reason='invalid' WHERE goal_id='g' AND id='a'"); err == nil {
		t.Fatal("invalid reason accepted")
	}
}

func checkPauseInstallRollback(t *testing.T) {
	s, path, _ := oldPauseStore(t)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_pause BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT,'pause rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(path); err == nil {
		other.Close()
		t.Fatal("fill failure ignored")
	}
	if found, err := columnExists(s.db, "tasks", "pause_reason"); err != nil || found {
		t.Fatal("failed install kept column", found, err)
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'task_pause_%'").Scan(&count); err != nil || count != 0 {
		t.Fatal("partial trigger installation", count, err)
	}
}

func checkPauseAnswerRace(t *testing.T) {
	for _, order := range []string{"stop-before-answer", "stop-start-before-answer", "answer-before-stop", "stop-before-expiry", "cold-reset"} {
		t.Run(order, func(t *testing.T) {
			s, path, ref := oldPauseStore(t)
			other, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			executionCommand(t, other, 0, "task", "start", "g/a")
			moveTask(t, other, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
			if order != "stop-before-expiry" {
				moveTask(t, s, ref, graph.Event{Kind: graph.AnswerWaitExpired})
			}
			task, err := s.Task(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			kind := graph.ExecutionStarted
			if order == "stop-before-expiry" {
				kind = graph.AnswerWaitExpired
			}
			tr, err := graph.Next(task, graph.Event{Kind: kind, AllDependenciesDone: true})
			if err != nil {
				t.Fatal(err)
			}
			if order == "answer-before-stop" {
				if err := s.ApplyTransition(context.Background(), ref, tr, time.Time{}); err != nil {
					t.Fatal(err)
				}
			}
			writeOldPauseStop(t, s, order)
			finishPauseRace(t, s, ref, tr, order)
			after, err := s.Task(context.Background(), ref)
			if err != nil || after.Status != graph.Paused || after.PauseReason != graph.UserStop || after.Attempt != 2 {
				t.Fatal(after, err)
			}
			state := executionState(t, s, ref.GoalID, ref.ID)
			wantGeneration := int64(2)
			if order == "stop-start-before-answer" {
				wantGeneration = 3
			}
			if state.Selected != (order == "stop-start-before-answer") || state.Generation != wantGeneration {
				t.Fatal("answer changed execution intent", state)
			}
		})
	}
}

func finishPauseRace(t *testing.T, s *Store, ref graph.TaskRef, tr graph.Transition, order string) {
	if order != "answer-before-stop" {
		if err := s.ApplyTransition(context.Background(), ref, tr, time.Time{}); !errors.Is(err, graph.ErrTransitionNotAllowed) {
			t.Fatal("stale wait transition accepted", tr, err)
		}
	}
	if order == "answer-before-stop" || order == "stop-before-expiry" {
		moveTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
	}
}

func writeOldPauseStop(t *testing.T, s *Store, order string) {
	if order == "cold-reset" {
		if _, err := s.ResetExecution(context.Background()); err != nil {
			t.Fatal(err)
		}
		return
	}
	// SQL from a writer that knows only execution selection and generation.
	if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=0,command_generation=2 WHERE goal_id='g' AND id='a'`); err != nil {
		t.Fatal(err)
	}
	if order == "stop-start-before-answer" {
		if _, err := s.db.Exec(`UPDATE tasks SET execution_selected=1,command_generation=3 WHERE goal_id='g' AND id='a'`); err != nil {
			t.Fatal(err)
		}
	}
}

func checkPauseStateWriter(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	executionCommand(t, s, 0, "task", "start", "g/a")
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	waiting := moveTask(t, s, ref, graph.Event{Kind: graph.AnswerWaitExpired})
	if waiting.PauseReason != graph.AnswerWait {
		t.Fatal(waiting)
	}
	tr, err := graph.Next(waiting, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*graph.Transition){
		func(tr *graph.Transition) { tr.FromPauseReason = graph.UserStop },
		func(tr *graph.Transition) { tr.PauseReason = graph.AnswerWait },
	} {
		invalid := tr
		change(&invalid)
		if err := s.ApplyTransition(context.Background(), ref, invalid, time.Time{}); !errors.Is(err, graph.ErrTransitionNotAllowed) {
			t.Fatal("invalid reason transition accepted", invalid, err)
		}
		after, err := s.Task(context.Background(), ref)
		if err != nil || !reflect.DeepEqual(after, waiting) {
			t.Fatal("rejected transition changed task", after, err)
		}
	}
	after := moveTask(t, s, ref, graph.Event{Kind: graph.ExecutionStarted, AllDependenciesDone: true})
	var stored string
	if err := s.db.QueryRow("SELECT pause_reason FROM tasks WHERE goal_id='g' AND id='a'").Scan(&stored); err != nil || stored != "" || after.PauseReason != "" || after.Status != graph.Running || after.Attempt != waiting.Attempt {
		t.Fatal("answer did not clear reason atomically", stored, after, err)
	}
}

func checkPauseOldState(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	for _, query := range []string{
		"UPDATE tasks SET status='paused',attempt=2 WHERE goal_id='g' AND id='a'",
		"UPDATE tasks SET status='running' WHERE goal_id='g' AND id='a'",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
		task, err := s.Task(context.Background(), ref)
		want := ""
		if task.Status == graph.Paused {
			want = graph.UserStop
		}
		var stored string
		if err := s.db.QueryRow("SELECT pause_reason FROM tasks WHERE goal_id='g' AND id='a'").Scan(&stored); err != nil || stored != want {
			t.Fatal(stored, want, err)
		}
		if err != nil || task.PauseReason != want {
			t.Fatal(task, err)
		}
	}
}
