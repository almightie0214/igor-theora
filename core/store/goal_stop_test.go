package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalStopAllowsCompareGoals(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := context.Background()
	const goal = "theora-compare-x"
	if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: "Compare", Spec: "s"}, []graph.Task{{GoalID: goal, ID: "p1-a", Status: graph.Pending, Compare: `{"pair":1}`}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, stopped := range []bool{true, false} {
		if changed, err := s.SetGoalStopped(ctx, goal, stopped); err != nil || !changed {
			t.Fatal(changed, err)
		}
		got, err := s.Goal(ctx, goal)
		if err != nil || got.Stopped != stopped {
			t.Fatal(got, err)
		}
		if changed, err := s.SetGoalStopped(ctx, goal, stopped); err != nil || changed {
			t.Fatal("not idempotent", changed, err)
		}
		if changed, err := s.SetGoalStopped(ctx, "theora-briefer", stopped); changed || !errors.Is(err, ErrGoalUnknown) {
			t.Fatal(changed, err)
		}
	}
}

func TestGoalStopped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	seedUpdateGoal(t, s)
	if _, err := s.db.Exec("ALTER TABLE goals DROP COLUMN stopped"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	g, err := s.Goal(ctx, "g")
	if err != nil || g.Stopped {
		t.Fatal("old Goal default", g, err)
	}
	checkGoalStoppedWrites(t, s, g.Seq)
	checkGoalStoppedErrors(t, s)
}

func checkGoalStoppedWrites(t *testing.T, s *Store, seq int) {
	ctx := context.Background()
	for _, stopped := range []bool{true, false, true} {
		changed, err := s.SetGoalStopped(ctx, "g", stopped)
		if err != nil || !changed {
			t.Fatal(changed, err)
		}
		changed, err = s.SetGoalStopped(ctx, "g", stopped)
		if err != nil || changed {
			t.Fatal("repeated write", changed, err)
		}
		goals, err := s.Goals(ctx)
		if err != nil || len(goals) != 1 || goals[0].Stopped != stopped {
			t.Fatal(goals, err)
		}
		bySeq, err := s.GoalBySeq(ctx, seq)
		if err != nil || bySeq.Stopped != stopped {
			t.Fatal(bySeq, err)
		}
	}
	if _, err := s.UpdateGoal(ctx, []byte(strings.Replace(updateOriginal, "goal spec", "changed spec", 1)), "human"); err != nil {
		t.Fatal(err)
	}
	g, err := s.Goal(ctx, "g")
	if err != nil || !g.Stopped {
		t.Fatal("update changed stop", g, err)
	}
}

func checkGoalStoppedErrors(t *testing.T, s *Store) {
	ctx := context.Background()
	for _, id := range []string{"missing", "theora-internal", BriefGoal} {
		if changed, err := s.SetGoalStopped(ctx, id, true); changed || !errors.Is(err, ErrGoalUnknown) {
			t.Fatal(id, changed, err)
		}
	}
	if _, err := s.CloseGoal(ctx, "g", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	for _, stopped := range []bool{false, true} {
		if changed, err := s.SetGoalStopped(ctx, "g", stopped); changed || !errors.Is(err, ErrGoalFinished) {
			t.Fatal(changed, err)
		}
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "done", Title: "Done", Spec: "s"}, []graph.Task{{GoalID: "done", ID: "t", Title: "T", Spec: "s", Status: graph.Pending, Touches: []string{"a"}}}, nil); err != nil {
		t.Fatal(err)
	}
	done := graph.TaskRef{GoalID: "done", ID: "t"}
	moveTask(t, s, done, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, done, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, done, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	if changed, err := s.SetGoalStopped(ctx, "done", true); changed || !errors.Is(err, ErrGoalFinished) {
		t.Fatal(changed, err)
	}
}
