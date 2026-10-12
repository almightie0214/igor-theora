package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func completeGoal(t *testing.T, s *Store, goal string) error {
	tasks, err := s.Tasks(context.Background(), goal)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		r := graph.TaskRef{GoalID: goal, ID: task.ID}
		if task.ID == "goal-review" {
			moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			if err := s.CompleteReviewedTask(context.Background(), goal, task.ID, "main-head", time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)); err != nil {
				return err
			}
		} else {
			if task.Status == graph.Pending {
				moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			}
			moveTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
		}
	}
	return nil
}

func TestGoalUpdateAllowsBlockedGoal(t *testing.T) {
	for _, reason := range []any{nil, "needs_input: answer", "CLOSED: not a close"} {
		s := newStore(t)
		ctx := context.Background()
		seedUpdateGoal(t, s)
		if _, err := s.db.Exec("UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id='g'", reason); err != nil {
			t.Fatal(err)
		}
		tasks, err := s.Tasks(ctx, "g")
		if err != nil || graph.GoalStatus(tasks) != "blocked" {
			t.Fatal(tasks, err)
		}
		data := strings.Replace(updateOriginal, "goal spec", "changed card", 1)
		if n, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		if err := s.SetGoalIssue(ctx, "g", 9); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGoalUpdateRejectsCompletedGoal(t *testing.T) {
	for _, state := range []string{"done", "closed", "mixed"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			seedUpdateGoal(t, s)
			if state != "done" {
				if state == "mixed" {
					r := graph.TaskRef{GoalID: "g", ID: "a"}
					moveTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
					moveTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
				}
				if _, err := s.CloseGoal(ctx, "g", "stopped", "human"); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := completeGoal(t, s, "g"); err != nil {
					t.Fatal(err)
				}
			}
			goal, err := s.Goal(ctx, "g")
			if err != nil || goal.LandedCommit != "" {
				t.Fatal(goal, err)
			}
			before := goalUpdateSnapshot(t, s)
			for _, data := range []string{strings.Replace(updateOriginal, "goal spec", "new card", 1), strings.Replace(updateOriginal, `"summary":"original summary"`, `"summary":"original summary","design":"new design"`, 1)} {
				n, err := s.UpdateGoal(ctx, []byte(data), "human")
				if n != 0 || err == nil || !strings.Contains(err.Error(), "goal_completed") {
					t.Fatal(n, err)
				}
				if before != goalUpdateSnapshot(t, s) {
					t.Fatal("rejected update changed state")
				}
			}
		})
	}
}
