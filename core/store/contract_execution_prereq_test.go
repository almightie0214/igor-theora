package store

import (
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkExecutionPrerequisites(t *testing.T) {
	t.Run("execution base and fix rounds", func(t *testing.T) {
		s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "base.sqlite3"), false)
		checkExecutionPrerequisiteState(t, s, ref, "", false, 1)
		newAttemptSource(t, s, ref, Run{Stage: "prepare"}, "succeeded", "", `{"base_commit":"first-base"}`)
		checkExecutionPrerequisiteState(t, s, ref, "first-base", false, 1)
		newAttemptSource(t, s, ref, Run{Stage: "review"}, "failed", graph.ReviewRejected, `{"continue":{"round":2,"stage":"implement"}}`)
		newAttemptSource(t, s, ref, Run{Stage: "implement", Round: 2}, "running", "", "")
		checkExecutionPrerequisiteState(t, s, ref, "first-base", false, 1)
		addRestartPrerequisite(t, s)
		checkExecutionPrerequisiteState(t, s, ref, "first-base", false, 2)
	})
	t.Run("unapplied advice becomes stale", func(t *testing.T) {
		s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "advice.sqlite3"), false)
		newAttemptSource(t, s, ref, Run{Stage: "prepare"}, "succeeded", "", `{"base_commit":"first-base"}`)
		storedSplitChoice(t, s, ref, splitChildren)
		checkExecutionPrerequisiteState(t, s, ref, "first-base", false, 1)
		addRestartPrerequisite(t, s)
		checkExecutionPrerequisiteState(t, s, ref, "first-base", true, 2)
	})
	t.Run("split retires base and applied advice", func(t *testing.T) {
		s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "split.sqlite3"), false)
		newAttemptSource(t, s, ref, Run{Stage: "prepare"}, "succeeded", "", `{"base_commit":"first-base"}`)
		source, decision := storedSplitChoice(t, s, ref, splitChildren)
		if err := s.ApplyAttemptSplit(t.Context(), ref, source, decision, designAt()); err != nil {
			t.Fatal(err)
		}
		checkExecutionPrerequisiteState(t, s, ref, "", false, 3)
		addRestartPrerequisite(t, s)
		checkExecutionPrerequisiteState(t, s, ref, "", false, 4)
		// The children finish before the next admitted prepare; the stored applied
		// split remains present but no longer owns the new execution's base.
		for _, item := range []graph.TaskRef{{GoalID: "g", ID: "small"}, {GoalID: "g", ID: "next"}, {GoalID: "outside", ID: "parked"}, {GoalID: "outside", ID: "other"}} {
			if _, err := s.db.Exec("UPDATE tasks SET status='done',merged_commit='child' WHERE goal_id=? AND id=?", item.GoalID, item.ID); err != nil {
				t.Fatal(err)
			}
		}
		moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		checkExecutionPrerequisiteState(t, s, ref, "", false, 4)
		newAttemptSource(t, s, ref, Run{Stage: "prepare"}, "succeeded", "", `{"base_commit":"new-base"}`)
		checkExecutionPrerequisiteState(t, s, ref, "new-base", false, 4)
	})
	t.Run("no edge is outside the predicate", func(t *testing.T) {
		s := newStore(t)
		ref := seedUpdateGoal(t, s)
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
		if _, err := s.RecordAttemptAdvice(t.Context(), ref, source, designAt()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.UpdateGoal(t.Context(), []byte(`{"id":"g","goal":{"spec":"changed"}}`), "human"); err != nil {
			t.Fatal(err)
		}
		checkExecutionPrerequisiteState(t, s, ref, "", false, 0)
	})
}

func checkExecutionPrerequisiteState(t *testing.T, s *Store, ref graph.TaskRef, base string, stale bool, count int) {
	t.Helper()
	got, err := s.ExecutionPrerequisites(t.Context(), ref)
	if err != nil || got.Base != base || got.Stale != stale || len(got.Prerequisites) != count {
		t.Fatalf("execution prerequisites: %+v %v; want base=%s stale=%v count=%d", got, err, base, stale, count)
	}
	if count == 1 && (got.Prerequisites[0].Status != graph.Done || got.Prerequisites[0].MergedCommit != "old-commit") {
		t.Fatalf("prerequisite state: %+v", got)
	}
}
