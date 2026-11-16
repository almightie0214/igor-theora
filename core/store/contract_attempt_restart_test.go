package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkRestartAttempt(t *testing.T) {
	for _, advice := range []bool{false, true} {
		name := "without advice"
		if advice {
			name = "pending advice"
		}
		t.Run(name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "restart.sqlite3"), false)
			var source, decision int64
			if advice {
				source, decision = storedSplitChoice(t, s, ref, splitChildren)
			}
			before := goalUpdateSnapshot(t, s, "attempt_advice", "events", "task_edges")
			selection := restartSelection(t, s)
			if err := s.RestartAttempt(t.Context(), ref, 1, designAt()); err != nil {
				t.Fatal(err)
			}
			checkRestartTask(t, s, ref, graph.ReadyStatus, 2, "")
			if before != goalUpdateSnapshot(t, s, "attempt_advice", "events", "task_edges") || selection != restartSelection(t, s) {
				t.Fatal("restart wrote advice, model turn, notice, edge or selection")
			}
			if pending, err := s.PendingAttemptChoice(t.Context(), ref); err != nil || pending != 0 {
				t.Fatalf("old advice still pending: %d %v", pending, err)
			}
			if advice {
				checkRetiredChoice(t, s, ref, source, decision, ErrAttemptMoved)
			}
		})
	}
	t.Run("refusals and no-ops", checkRestartRefusals)
	t.Run("joined descendants", checkRestartChildren)
	t.Run("choice definition changed", checkRestartStaleChoice)
	t.Run("already applied choices", checkRestartAppliedChoices)
}

func checkRestartRefusals(t *testing.T) {
	for _, row := range []struct {
		name, mutation string
		open, reject   bool
		status         graph.Status
		attempt        int
		pause          string
	}{
		{name: "open root", open: true, reject: true},
		{name: "no edge", mutation: "DELETE FROM task_edges WHERE goal_id='g' AND to_task='a'", reject: true},
		{name: "not running", mutation: "UPDATE tasks SET status='ready' WHERE goal_id='g' AND id='a'", status: graph.ReadyStatus, attempt: 1},
		{name: "attempt moved", mutation: "UPDATE tasks SET attempt=2 WHERE goal_id='g' AND id='a'", status: graph.Running, attempt: 2},
		{name: "user stop", mutation: "UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'", status: graph.Paused, attempt: 1, pause: graph.UserStop},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "refuse.sqlite3"), false)
			if row.open {
				newAttemptSource(t, s, ref, Run{Stage: "implement"}, "running", "", "")
			}
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			before := goalUpdateSnapshot(t, s)
			err := s.RestartAttempt(t.Context(), ref, 1, designAt())
			if row.reject {
				if err == nil || before != goalUpdateSnapshot(t, s) {
					t.Fatalf("refusal: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkRestartTask(t, s, ref, row.status, row.attempt, row.pause)
		})
	}
}

func checkRestartChildren(t *testing.T) {
	for _, stage := range []string{"implement", "advisor"} {
		t.Run(stage, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "children.sqlite3"), false)
			source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
			var child int64
			var err error
			if stage == "advisor" {
				advice, recordErr := s.RecordAttemptAdvice(t.Context(), ref, source, designAt())
				if recordErr != nil {
					t.Fatal(recordErr)
				}
				run, startErr := s.StartAdvisor(t.Context(), source, source, "failure", adviceJSON(advice), designAt())
				child, err = run.ID, startErr
			} else {
				child, err = s.StartRun(t.Context(), Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: source, Attempt: 1, Round: 1, Stage: stage, StartedAt: designAt()})
			}
			if err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			if err := s.RestartAttempt(t.Context(), ref, 1, designAt()); err == nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("open child %d: %v", child, err)
			}
			if stage == "advisor" {
				err = s.FinishAdvisor(t.Context(), child, "interrupted", graph.Interrupted, "{}", designAt())
			} else {
				err = s.FinishRun(t.Context(), child, "interrupted", graph.Interrupted, "{}", designAt())
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.RestartAttempt(t.Context(), ref, 1, designAt()); err != nil {
				t.Fatal(err)
			}
			checkRestartTask(t, s, ref, graph.ReadyStatus, 2, "")
		})
	}
}

func checkRestartStaleChoice(t *testing.T) {
	s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "stale.sqlite3"), false)
	source, decision := storedSplitChoice(t, s, ref, splitChildren)
	addRestartPrerequisite(t, s)
	checkRetiredChoice(t, s, ref, source, decision, ErrFailureSourceChanged)
}

func checkRestartAppliedChoices(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(map[bool]string{false: "retry", true: "split"}[split], func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "applied.sqlite3"), false)
			source, decision := storedSplitChoice(t, s, ref, splitChildren)
			apply := func() error {
				if split {
					return s.ApplyAttemptSplit(t.Context(), ref, source, decision, designAt())
				}
				return s.ApplyAttemptContinue(t.Context(), ref, source, restartPlan(source), designAt(), false)
			}
			if err := apply(); err != nil {
				t.Fatal(err)
			}
			addRestartPrerequisite(t, s)
			before := goalUpdateSnapshot(t, s)
			if err := apply(); err != nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("applied retry changed state: %v", err)
			}
			if err := s.RestartAttempt(t.Context(), ref, 1, designAt()); err != nil || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("late restart changed winner: %v", err)
			}
		})
	}
}

func restartPlan(source int64) ModelTurn {
	return ModelTurn{SourceRun: source, Attempt: 2, Generation: 1, Chain: []byte(`[{}]`), Cycle: true}
}

func checkRetiredChoice(t *testing.T, s *Store, ref graph.TaskRef, source, decision int64, want error) {
	t.Helper()
	before := goalUpdateSnapshot(t, s)
	for _, err := range []error{
		s.ApplyAttemptContinue(t.Context(), ref, source, restartPlan(source), designAt(), false),
		s.ApplyAttemptSplit(t.Context(), ref, source, decision, designAt()),
	} {
		if !errors.Is(err, want) || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("choice error=%v want=%v or changed state", err, want)
		}
	}
}

func addRestartPrerequisite(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.UpdateGoal(t.Context(), []byte(`{"id":"g","update":[{"id":"a","add_deps":["outside/other"]}]}`), "human")
	if err != nil {
		t.Fatal(err)
	}
}

func restartSelection(t *testing.T, s *Store) string {
	t.Helper()
	var value string
	if err := s.db.QueryRow(`SELECT json_array(execution_selected,command_generation) FROM tasks WHERE goal_id='g' AND id='a'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func checkRestartTask(t *testing.T, s *Store, ref graph.TaskRef, status graph.Status, attempt int, pause string) {
	t.Helper()
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != status || task.Attempt != attempt || task.PauseReason != pause {
		t.Fatalf("restart task: %+v %v", task, err)
	}
}

func checkPrerequisiteStates(t *testing.T) {
	for _, state := range []graph.Status{graph.ReadyStatus, graph.Running, graph.Paused} {
		t.Run(string(state), func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			if state != graph.ReadyStatus {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			}
			if state == graph.Paused {
				moveTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
			}
			before, _ := s.Task(t.Context(), ref)
			_, err := s.UpdateGoal(t.Context(), []byte(`{"id":"g","add":[{"id":"p","title":"Prior","spec":"prior","touches":["prior/"]}],"update":[{"id":"a","add_deps":["p"]}]}`), "human")
			if err != nil {
				t.Fatal(err)
			}
			after, err := s.Task(t.Context(), ref)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("edge changed task: %+v %+v %v", before, after, err)
			}
			if state == graph.ReadyStatus {
				moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesAdded})
				p := graph.TaskRef{GoalID: "g", ID: "p"}
				moveTask(t, s, p, graph.Event{Kind: graph.AttemptStarted})
				moveTask(t, s, p, graph.Event{Kind: graph.AttemptMerged, Commit: "prior"})
				moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
				tr, err := graph.Next(after, graph.Event{Kind: graph.DependenciesAdded})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.ApplyTransition(t.Context(), ref, tr, designAt()); !errors.Is(err, graph.ErrTransitionNotAllowed) {
					t.Fatalf("accepted stale pending transition: %v", err)
				}
			}
		})
	}
	t.Run("compare refused", func(t *testing.T) {
		s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "compare.sqlite3"), false)
		if _, err := s.db.Exec("UPDATE tasks SET compare='fixed' WHERE goal_id=? AND id=?", ref.GoalID, ref.ID); err != nil {
			t.Fatal(err)
		}
		before := goalUpdateSnapshot(t, s)
		_, err := s.UpdateGoal(t.Context(), []byte(`{"id":"g","update":[{"id":"a","add_deps":["outside/other"]}]}`), "human")
		var se *graph.SpecError
		if !errors.As(err, &se) || se.Rule != "deps_changed" || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("compare deps: %v", err)
		}
	})
}
