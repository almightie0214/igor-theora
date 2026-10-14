package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

const updateOriginal = `{"id":"g","title":"goal","summary":"original summary","spec":"goal spec","tasks":[{"id":"a","title":"first","spec":"first spec","touches":["core/store/","cmd/theora/"]},{"id":"b","title":"second","spec":"second spec","touches":["core/store/"],"deps":["a"]},{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["cmd/theora/","core/store/"],"deps":["a","b"]}]}`

func seedUpdateGoal(t *testing.T, s *Store) graph.TaskRef {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(updateOriginal))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "a"}
}

func TestGoalUpdateChangesSpecs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	// prepare reads these values once. Updating the database must not mutate
	// this attempt's snapshot, but a fresh read for the next packet must change.
	currentTask, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	currentGoals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data := strings.NewReplacer("goal spec", "new goal spec", "original summary", "new summary", `"title":"goal"`, `"title":"new goal"`, "first spec", "new first spec", `"title":"first"`, `"title":"new first"`).Replace(updateOriginal)
	count, err := s.UpdateGoal(ctx, []byte(data), "human")
	if err != nil || count != 2 {
		t.Fatalf("update: count=%d err=%v", count, err)
	}
	nextTask, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	nextGoals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("packet source snapshots", func(t *testing.T) {
		if currentTask.Spec != "first spec" || currentGoals[0].Spec != "goal spec" || nextTask.Spec != "new first spec" || nextGoals[0].Spec != "new goal spec" || nextTask.Title != "new first" || nextGoals[0].Title != "new goal" || currentGoals[0].Summary != "original summary" || nextGoals[0].Summary != "new summary" {
			t.Fatalf("packet source values: current=%+v %+v next=%+v %+v", currentTask, currentGoals, nextTask, nextGoals)
		}
		wantTask := currentTask
		wantTask.Title, wantTask.Spec = "new first", "new first spec"
		if !reflect.DeepEqual(wantTask, nextTask) {
			t.Fatalf("lifecycle or touches changed: before=%+v after=%+v", currentTask, nextTask)
		}
	})
	before := goalUpdateSnapshot(t, s)
	count, err = s.UpdateGoal(ctx, []byte(data), "human")
	if err != nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("no-op update: count=%d err=%v", count, err)
	}
}

func TestGoalUpdateChangesTouches(t *testing.T) {
	for _, state := range []graph.Status{graph.Pending, graph.Running} {
		t.Run(string(state), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			ref := seedUpdateGoal(t, s)
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			var runID int64
			data := strings.Replace(updateOriginal, `"touches":["core/store/","cmd/theora/"]`, `"touches":["core/graph/","cmd/theora/"]`, 1)
			if state == graph.Pending {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
				ref.ID = "b"
				data = strings.Replace(updateOriginal, `"touches":["core/store/"]`, `"touches":["core/graph/"]`, 1)
			} else {
				runID = actionRun(t, s, ref, "prepare", "")
			}
			before, err := s.Task(ctx, ref)
			if err != nil || before.Status != state || touchesStartableCount(t, s, ref) != 1 {
				t.Fatalf("initial task/scheduling: %+v %v", before, err)
			}
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			if err != nil || count != 1 {
				t.Fatalf("touches update: count=%d err=%v", count, err)
			}
			after, err := s.Task(ctx, ref)
			want := before
			want.Touches = []string{"core/graph/"}
			if state == graph.Running {
				want.Touches = append(want.Touches, "cmd/theora/")
			}
			if err != nil || !reflect.DeepEqual(after, want) || touchesStartableCount(t, s, ref) != 0 {
				t.Fatalf("updated task/scheduling: got=%+v want=%+v err=%v", after, want, err)
			}
			if runID != 0 {
				checkTouchesAction(t, s, runID, want.Touches)
			}
			snapshot := goalUpdateSnapshot(t, s)
			if count, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || count != 0 || snapshot != goalUpdateSnapshot(t, s) {
				t.Fatalf("touches no-op: count=%d err=%v", count, err)
			}
		})
	}
}

func checkTouchesAction(t *testing.T, s *Store, runID int64, want []string) {
	events, err := s.Events(context.Background(), runID)
	if err != nil || len(events) != 1 || events[0].Kind != "note" {
		t.Fatalf("touches action: %+v %v", events, err)
	}
	var note struct {
		Action struct {
			By, Action string
			Changed    struct{ Task graph.Task }
		} `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil || note.Action.By != "human" || note.Action.Action != "update_goal" || !reflect.DeepEqual(note.Action.Changed.Task.Touches, want) {
		t.Fatalf("changed.task.touches: %s %v", events[0].Payload, err)
	}
}

// Read the next scheduling inputs from the store, not the update JSON.
func touchesStartableCount(t *testing.T, s *Store, ref graph.TaskRef) int {
	tasks, err := s.Tasks(context.Background(), ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(context.Background(), ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	probe := graph.Task{GoalID: "probe", ID: "t", Status: graph.ReadyStatus, Touches: []string{"core/graph/"}}
	for _, task := range tasks {
		if task.ID == ref.ID && task.Status == graph.Running {
			return len(graph.Startable(graph.Ready([]graph.Task{probe}, nil), []graph.Task{task}, nil))
		}
	}
	return len(graph.Startable(graph.Ready(tasks, edges), []graph.Task{probe}, nil))
}

func TestGoalUpdateTouchesOutsideAllowed(t *testing.T) {
	base := `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["core/store/"],"allowed":["core/"]}]}`
	for _, allowed := range []string{`,"allowed":["core/store/"]`, ""} {
		t.Run(allowed, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(base))
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			data := strings.NewReplacer(`"title":"goal"`, `"title":"changed"`, `"touches":["core/store/"]`, `"touches":["docs/new.go"]`, `,"allowed":["core/"]`, allowed).Replace(base)
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || invalid.Rule != "touches_outside_allowed" || invalid.Path != "$.tasks[0].touches[0]" || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject outside allowed atomically: count=%d err=%v", count, err)
			}
		})
	}
}

func TestGoalUpdateRejectsStructureChanges(t *testing.T) {
	base := strings.Replace(updateOriginal, "goal spec", "changed goal spec", 1)
	cases := []struct{ name, data string }{
		{"addition", strings.TrimSuffix(base, "]}") + `,{"id":"c","title":"added","spec":"added","touches":["core/store/"]}]}`},
		{"deletion", base[:strings.Index(base, `,{"id":"b"`)] + `]}`},
		{"replacement", strings.Replace(base, `"id":"b"`, `"id":"c"`, 1)},
		{"deps removal", strings.Replace(base, `,"deps":["a"]`, "", 1)},
		{"deps addition", base},
		{"done touches", strings.Replace(base, "core/store/", "core/graph/", 1)},
		{"done spec", strings.Replace(base, "first spec", "changed task spec", 1)},
		{"done title", strings.Replace(base, `"title":"first"`, `"title":"changed"`, 1)},
		{"unknown goal", strings.Replace(base, `"id":"g"`, `"id":"unknown"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			if strings.HasPrefix(tc.name, "done") {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
			}
			if tc.name == "deps addition" {
				if _, err := s.db.Exec("DELETE FROM task_edges"); err != nil {
					t.Fatal(err)
				}
			}
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(tc.data), "human")
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject atomically: count=%d err=%v", count, err)
			}
			if tc.name == "done touches" && invalid.Rule != "done_task_changed" {
				t.Fatalf("done touches rule: %s", invalid.Rule)
			}
		})
	}
}

func TestGoalUpdateValidatesLikeAdd(t *testing.T) {
	s := newStore(t)
	seedUpdateGoal(t, s)
	before := goalUpdateSnapshot(t, s)
	for _, data := range []string{
		strings.Replace(updateOriginal, `"id":"g"`, `"id":"Bad"`, 1),
		strings.Replace(updateOriginal, `"title":"goal"`, `"title":""`, 1),
		strings.Replace(updateOriginal, `"spec":"goal spec"`, `"spec":""`, 1),
		strings.Replace(updateOriginal, `"title":"goal"`, `"title":"`+strings.Repeat("x", 201)+`"`, 1),
		strings.Replace(updateOriginal, "goal spec", strings.Repeat("x", 65537), 1),
		strings.Replace(updateOriginal, `"id":"b"`, `"id":"a"`, 1),
		strings.Replace(updateOriginal, `"deps":["a"]`, `"deps":["missing"]`, 1),
		strings.Replace(updateOriginal, `"title":"first"`, `"deps":["b"],"title":"first"`, 1),
		strings.Replace(updateOriginal, "core/store/", "../outside", 1),
		strings.Replace(updateOriginal, `,"touches":["core/store/","cmd/theora/"]`, "", 1),
		strings.Replace(updateOriginal, `"id":"g"`, `"extra":true,"id":"g"`, 1),
		updateOriginal + `{}`,
	} {
		_, _, _, addErr := graph.ParseGoalSpec([]byte(data))
		count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
		if addErr == nil || err == nil || err.Error() != addErr.Error() || count != 0 || before != goalUpdateSnapshot(t, s) {
			t.Fatalf("validation mismatch: count=%d update=%v add=%v", count, err, addErr)
		}
	}
}

func TestGoalUpdateAllowsUnchangedDoneAndOrdering(t *testing.T) {
	s := newStore(t)
	ref := seedUpdateGoal(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	beforeTask, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	data := strings.NewReplacer("goal spec", "new goal spec", `"core/store/","cmd/theora/"`, `"cmd/theora/","core/store/"`).Replace(updateOriginal)
	count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
	if err != nil || count != 1 {
		t.Fatalf("unchanged done task: count=%d err=%v", count, err)
	}
	afterTask, err := s.Task(context.Background(), ref)
	if err != nil || !reflect.DeepEqual(beforeTask, afterTask) {
		t.Fatalf("done task mutated: %+v %v", afterTask, err)
	}
}

func TestGoalUpdateRollsBackWriteFailure(t *testing.T) {
	s := newStore(t)
	seedUpdateGoal(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_task_update BEFORE UPDATE OF spec ON tasks WHEN NEW.id='b' BEGIN SELECT RAISE(ABORT,'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	before := goalUpdateSnapshot(t, s)
	data := strings.NewReplacer("goal spec", "new goal spec", "first spec", "new first spec", "second spec", "new second spec").Replace(updateOriginal)
	count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
	if err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
		t.Fatalf("write failure partially applied: count=%d err=%v", count, err)
	}
}

// Include timestamps and every lifecycle/run/event column in atomicity checks.
func goalUpdateSnapshot(t *testing.T, s *Store) string {
	var snapshot []any
	for _, table := range []string{"goals", "tasks", "task_edges", "runs", "events"} {
		rows, err := s.db.Query("SELECT * FROM " + table + " ORDER BY 1,2")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			snapshot = append(snapshot, values)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(fmt.Errorf("snapshot: %w", err))
	}
	return string(data)
}
