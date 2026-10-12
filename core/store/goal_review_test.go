package store

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func reviewGoalJSON(t *testing.T, s *Store, id, design string) []byte {
	tasks, err := s.Tasks(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defs := []map[string]any{}
	for _, task := range tasks {
		deps := []string{}
		for _, edge := range edges {
			if edge.To == task.ID {
				deps = append(deps, edge.From)
			}
		}
		allowed := task.Allowed
		if allowed == nil {
			allowed = []string{}
		}
		defs = append(defs, map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches, "allowed": allowed, "deps": deps})
	}
	data, err := json.Marshal(map[string]any{"id": id, "title": "Goal", "spec": "Goal spec", "design": design, "tasks": defs})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func reviewTaskDefinitions(kind string) []graph.Task {
	tasks := []graph.Task{{GoalID: "g", ID: "a", Title: "A", Spec: "A spec", Status: graph.ReadyStatus, Touches: []string{"src/a.txt"}, Allowed: []string{"src/a.txt"}}}
	if kind != "single" {
		tasks = append(tasks, graph.Task{GoalID: "g", ID: "b", Title: "B", Spec: "B spec", Status: graph.ReadyStatus, Touches: []string{"src/b.txt"}, Allowed: []string{"src/b.txt"}})
	}
	if kind == "exists" {
		tasks[1].ID = "goal-review"
	}
	if kind == "prose" {
		tasks[1].Allowed = nil
	}
	if kind == "touch-limit" || kind == "allowed-limit" {
		count, touched := 26, 26
		if kind == "allowed-limit" {
			count, touched = 60, 1
		}
		for i := range tasks {
			tasks[i].Touches, tasks[i].Allowed = nil, nil
			for n := 0; n < count; n++ {
				file := fmt.Sprintf("src/%s/f%d.txt", tasks[i].ID, n)
				tasks[i].Allowed = append(tasks[i].Allowed, file)
				if n < touched {
					tasks[i].Touches = append(tasks[i].Touches, file)
				}
			}
		}
	}
	return tasks
}

func checkReviewPaths(t *testing.T, kind string, review graph.Task) {
	if kind == "union" && (!reflect.DeepEqual(review.Touches, []string{"src/a.txt", "src/b.txt"}) || !reflect.DeepEqual(review.Allowed, review.Touches)) {
		t.Fatal(review)
	}
	if kind == "touch-limit" || kind == "allowed-limit" {
		if !reflect.DeepEqual(review.Touches, []string{"src/a/", "src/b/"}) || !reflect.DeepEqual(review.Allowed, review.Touches) {
			t.Fatal(review)
		}
	}
	if kind == "prose" && len(review.Allowed) != 0 {
		t.Fatal(review)
	}
}

func TestGoalAddAppendsGoalReview(t *testing.T) {
	for _, kind := range []string{"single", "exists", "union", "touch-limit", "allowed-limit", "prose"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			tasks := reviewTaskDefinitions(kind)
			if err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "Goal", Spec: "Goal spec"}, tasks, nil); err != nil {
				t.Fatal(err)
			}
			got, err := s.Tasks(context.Background(), "g")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "single" || kind == "exists" {
				if len(got) != len(tasks) {
					t.Fatal(got)
				}
				return
			}
			if len(got) != 3 || got[2].ID != "goal-review" {
				t.Fatal(got)
			}
			checkReviewPaths(t, kind, got[2])
			_, parsed, edges, err := graph.ParseGoalSpec(reviewGoalJSON(t, s, "g", ""))
			if err != nil || len(parsed) != 3 || len(edges) != 2 {
				t.Fatalf("round trip: %v %v %v", parsed, edges, err)
			}
		})
	}
}

func readyReviewedGoal(t *testing.T, s *Store) graph.TaskRef {
	seedUpdateGoal(t, s)
	for _, id := range []string{"a", "b"} {
		r := graph.TaskRef{GoalID: "g", ID: id}
		if id == "b" {
			moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		}
		moveTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
		moveTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	}
	r := graph.TaskRef{GoalID: "g", ID: "goal-review"}
	moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	return r
}

func TestGoalUpdateRejectsDesignAfterGoalReviewStarts(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	r := readyReviewedGoal(t, s)
	old, err := s.Goal(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	data := reviewGoalJSON(t, s, "g", "new design")
	// Update wins the gap between the engine's selection and run insertion.
	if _, err := s.UpdateGoal(ctx, data, "human"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	if id, _, err := s.StartGoalReviewRun(ctx, "g", r.ID, DesignHash(old.Design), now); err != nil || id != 0 {
		t.Fatalf("stale start: %d %v", id, err)
	}
	if id, _, err := s.StartGoalReviewRun(ctx, "g", r.ID, DesignHash("new design"), now); err != nil || id != 0 {
		t.Fatalf("unpublished start: %d %v", id, err)
	}
	if err := s.SetGoalDesignPublished(ctx, "g", "new design", DesignHash("new design")); err != nil {
		t.Fatal(err)
	}
	id, design, err := s.StartGoalReviewRun(ctx, "g", r.ID, DesignHash("new design"), now)
	if err != nil || id == 0 || design != "new design" {
		t.Fatalf("start: %d %q %v", id, design, err)
	}
	if _, err := s.UpdateGoal(ctx, reviewGoalJSON(t, s, "g", "changed"), "human"); err == nil {
		t.Fatal(err)
	}
	// Same design, mutable Goal card fields retain the existing update rules.
	if _, err := s.UpdateGoal(ctx, []byte(strings.Replace(string(data), "Goal spec", "Updated purpose", 1)), "human"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, "", Usage{}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGoal(ctx, reviewGoalJSON(t, s, "g", ""), "human"); err == nil {
		t.Fatal("interrupted run did not fix design")
	}
}
