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

func startSelectedReview(t *testing.T, s *Store) (graph.TaskRef, int64, time.Time) {
	r := readyReviewedGoal(t, s)
	ctx := context.Background()
	goal, err := s.Goal(ctx, r.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetGoalDesignPublished(ctx, goal.ID, goal.Design, DesignHash(goal.Design)); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)
	if id, _, err := s.StartGoalReviewRun(ctx, r.GoalID, r.ID, DesignHash(goal.Design), at); err != nil || id != 0 {
		t.Fatalf("unselected review started: %d %v", id, err)
	}
	executionCommand(t, s, 0, "task", "start", "g/goal-review")
	id, _, err := s.StartGoalReviewRun(ctx, r.GoalID, r.ID, DesignHash(goal.Design), at)
	if err != nil || id == 0 {
		t.Fatalf("selected review not started: %d %v", id, err)
	}
	return r, id, at
}

func TestGoalReviewRunInterrupt(t *testing.T) {
	t.Parallel()
	s, _ := newExecutionStore(t)
	r, id, at := startSelectedReview(t, s)
	ctx := context.Background()
	usage := Usage{Input: 31, Output: 7, CachedInput: 11}
	if err := s.InterruptGoalReviewRun(ctx, id, Usage{Input: -1}); err == nil {
		t.Fatal("negative usage accepted")
	}
	if err := s.InterruptGoalReviewRun(ctx, 0, usage); err == nil {
		t.Fatal("missing run accepted")
	}
	if err := s.InterruptGoalReviewRun(ctx, id, usage); err != nil {
		t.Fatal(err)
	}
	run, err := s.LastRun(ctx, r, "goal_review")
	if err != nil || run.Status != "running" || run.Failure != graph.Interrupted || run.Usage != usage || !run.FinishedAt.IsZero() {
		t.Fatalf("interruption lost durable ownership or usage: %+v %v", run, err)
	}
	checkExecutionSelected(t, s, "g", r.ID, true, 1)
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"verdict":"pass"}`, usage, at); err != nil {
		t.Fatal(err)
	}
	if err := s.InterruptGoalReviewRun(ctx, id, Usage{Input: 99}); err == nil {
		t.Fatal("closed PASS overwritten")
	}
	run, err = s.LastRun(ctx, r, "goal_review")
	if err != nil || run.Status != "succeeded" || run.Usage != usage || run.Result != `{"verdict":"pass"}` {
		t.Fatalf("PASS changed: %+v %v", run, err)
	}
}

func TestGoalReviewRunStop(t *testing.T) {
	for _, immediate := range []bool{false, true} {
		t.Run(fmt.Sprint(immediate), func(t *testing.T) {
			t.Parallel()
			s, _ := newExecutionStore(t)
			r, id, at := startSelectedReview(t, s)
			ctx := context.Background()
			generation := executionCommand(t, s, 1, "task", "stop", "g/goal-review")
			if immediate {
				generation = executionCommand(t, s, generation, "task", "start", "g/goal-review")
			}
			usage := Usage{Input: 31, Output: 7, CachedInput: 11}
			if err := s.StopGoalReviewRun(ctx, id, usage, at); err != nil {
				t.Fatal(err)
			}
			checkStoppedGoalReviewRun(t, s, r, usage)
			checkExecutionSelected(t, s, "g", r.ID, immediate, generation)
			if err := s.StopGoalReviewRun(ctx, id, usage, at); err == nil {
				t.Fatal("closed run stopped twice")
			}
			goal, err := s.Goal(ctx, r.GoalID)
			if err != nil {
				t.Fatal(err)
			}
			if !immediate {
				if next, _, err := s.StartGoalReviewRun(ctx, r.GoalID, r.ID, DesignHash(goal.Design), at); err != nil || next != 0 {
					t.Fatalf("unselected paused review started: %d %v", next, err)
				}
				executionCommand(t, s, generation, "task", "start", "g/goal-review")
			}
			next, _, err := s.StartGoalReviewRun(ctx, r.GoalID, r.ID, DesignHash(goal.Design), at)
			if err != nil || next <= id {
				t.Fatalf("review restart: %d %v", next, err)
			}
			task, err := s.Task(ctx, r)
			if err != nil || task.Status != graph.ReadyStatus || task.Attempt != 0 {
				t.Fatalf("review turned into implementation: %+v %v", task, err)
			}
			if duplicate, _, err := s.StartGoalReviewRun(ctx, r.GoalID, r.ID, DesignHash(goal.Design), at); err != nil || duplicate != 0 {
				t.Fatalf("duplicate review: %d %v", duplicate, err)
			}
		})
	}
}

func checkStoppedGoalReviewRun(t *testing.T, s *Store, r graph.TaskRef, usage Usage) {
	ctx := context.Background()
	task, err := s.Task(ctx, r)
	if err != nil || task.Status != graph.Paused || task.Attempt != 0 {
		t.Fatalf("not paused: %+v %v", task, err)
	}
	run, err := s.LastRun(ctx, r, "goal_review")
	if err != nil || run.Status != "interrupted" || run.Failure != graph.Interrupted || run.Usage != usage || run.Result != "" {
		t.Fatalf("not closed with usage: %+v %v", run, err)
	}
}

func TestGoalReviewRunStopRollback(t *testing.T) {
	t.Parallel()
	s, _ := newExecutionStore(t)
	r, id, at := startSelectedReview(t, s)
	ctx := context.Background()
	if _, err := s.db.Exec("UPDATE run_control SET execution_contract=0"); err != nil {
		t.Fatal(err)
	}
	if err := s.StopGoalReviewRun(ctx, id, Usage{}, at); err == nil {
		t.Fatal("contract 0 accepted pause")
	}
	if _, err := s.db.Exec("UPDATE run_control SET execution_contract=1; CREATE TRIGGER fail_review_close BEFORE UPDATE OF finished_at ON runs BEGIN SELECT RAISE(ABORT,'close failed'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.StopGoalReviewRun(ctx, id, Usage{}, at); err == nil {
		t.Fatal("close failure ignored")
	}
	task, err := s.Task(ctx, r)
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatalf("failed close left partial pause: %+v %v", task, err)
	}
	run, err := s.LastRun(ctx, r, "goal_review")
	if err != nil || run.Status != "running" {
		t.Fatalf("failed close changed run: %+v %v", run, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_review_close"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"verdict":"pass"}`, Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.StopGoalReviewRun(ctx, id, Usage{}, at); err == nil {
		t.Fatal("durable PASS was treated as open work")
	}
}
