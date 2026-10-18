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
			if tc.name == "deletion" && (invalid.Rule != "task_deleted" || invalid.Path != "$.tasks") {
				t.Fatalf("deletion rule: %+v", invalid)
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

func addUpdateTask(base, task string) string {
	return strings.TrimSuffix(base, "]}") + "," + task + "]}"
}

const updateAdded = `{"id":"c","title":"added","spec":"added spec","touches":["docs/new.go"],"allowed":["docs/new.go"],"deps":["b"]}`

func TestGoalUpdateAddsTask(t *testing.T) {
	for _, includeEdge := range []bool{false, true} {
		t.Run(fmt.Sprint(includeEdge), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			base := strings.ReplaceAll(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","allowed":["core/","cmd/theora/"]`)
			base = strings.ReplaceAll(base, `"spec":"second spec"`, `"spec":"second spec","allowed":["core/"]`)
			seedTaskAddition(t, s, base)
			review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
			if err != nil {
				t.Fatal(err)
			}
			// Omitted allowed on old Tasks must use their stored values. The
			// review's file scope is stale and must be ignored on this addition.
			data := addUpdateTask(updateOriginal, updateAdded)
			if includeEdge {
				data = strings.Replace(data, `"deps":["a","b"]`, `"deps":["a","b","c"]`, 1)
			} else {
				data = strings.Replace(data, `,"deps":["a","b"]`, "", 1)
			}
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			if err != nil || count != 2 {
				t.Fatalf("addition: count=%d err=%v", count, err)
			}
			checkAddedTask(t, s, review.Seq+1)
			checkAddedReviewEdges(t, s, "a", "b", "c")
			checkAdditionReady(t, s)
		})
	}
}

func checkAddedTask(t *testing.T, s *Store, seq int) {
	ctx := context.Background()
	added, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "c"})
	if err != nil || added.Status != graph.Pending || added.Attempt != 0 || added.Seq != seq {
		t.Fatalf("new task: %+v %v", added, err)
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || !reflect.DeepEqual(review.Touches, []string{"cmd/theora/", "core/store/", "docs/new.go"}) || !reflect.DeepEqual(review.Allowed, []string{"cmd/theora/", "core/", "docs/new.go"}) {
		t.Fatalf("review scope: %+v %v", review, err)
	}
	var runs, notes int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM runs WHERE task_id='c'").Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&notes); err != nil || runs != 0 || notes != 0 {
		t.Fatalf("new task action/run: runs=%d notes=%d err=%v", runs, notes, err)
	}
}

func seedTaskAddition(t *testing.T, s *Store, data string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func checkAddedReviewEdges(t *testing.T, s *Store, ids ...string) {
	edges, err := s.Edges(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, edge := range edges {
		if edge.To == "goal-review" {
			sources = append(sources, edge.From)
		}
	}
	if !samePrefixes(sources, ids) {
		t.Fatalf("review dependencies: got=%v want=%v", sources, ids)
	}
}

func additionReady(t *testing.T, s *Store) []string {
	tasks, err := s.Tasks(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	edges, err := s.Edges(context.Background(), "g")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, ref := range graph.Ready(tasks, edges) {
		ids = append(ids, ref.ID)
	}
	return ids
}

func checkAdditionReady(t *testing.T, s *Store) {
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"a"}) {
		t.Fatalf("before dependencies: %v", ids)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"b"}) {
		t.Fatalf("after first dependency: %v", ids)
	}
	ref.ID = "b"
	moveTask(t, s, ref, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "b-commit"})
	if ids := additionReady(t, s); !reflect.DeepEqual(ids, []string{"c"}) {
		t.Fatalf("new task must precede review: %v", ids)
	}
}

func TestGoalUpdateAddsGoalReview(t *testing.T) {
	base := `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"a","title":"first","spec":"first spec","touches":["src/a"],"allowed":["src/a"]}]}`
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			s := newStore(t)
			seedTaskAddition(t, s, base)
			data := addUpdateTask(base, `{"id":"b","title":"second","spec":"second spec","touches":["src/b"],"allowed":["src/b"]}`)
			if explicit {
				data = addUpdateTask(data, `{"id":"goal-review","title":"custom review","spec":"custom spec","touches":["src/"],"allowed":["src/"],"deps":["a","b"]}`)
			}
			count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
			if err != nil || count != 2 {
				t.Fatalf("add review: count=%d err=%v", count, err)
			}
			checkCreatedReview(t, s, explicit)
			checkAddedReviewEdges(t, s, "a", "b")
		})
	}
}

func checkCreatedReview(t *testing.T, s *Store, explicit bool) {
	ctx := context.Background()
	a, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "b"})
	if err != nil || b.Status != graph.ReadyStatus || b.Seq != a.Seq+1 {
		t.Fatalf("independent added task: %+v %v", b, err)
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || review.Status != graph.Pending || review.Seq != b.Seq+1 {
		t.Fatalf("review: %+v %v", review, err)
	}
	if explicit {
		if review.Title != "custom review" || !reflect.DeepEqual(review.Allowed, []string{"src/"}) {
			t.Fatalf("explicit review replaced: %+v", review)
		}
		return
	}
	if !reflect.DeepEqual(review.Touches, []string{"src/a", "src/b"}) || !reflect.DeepEqual(review.Allowed, review.Touches) {
		t.Fatalf("generated review scope: %+v", review)
	}
}

func TestGoalUpdateAddsLinkedTasks(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	base := strings.Replace(updateOriginal, `"spec":"second spec"`, `"spec":"second spec","allowed":["core/store/"]`, 1)
	seedTaskAddition(t, s, base)
	oldReview, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil {
		t.Fatal(err)
	}
	// Change an old Task's scope, keep b's allowed by omission, and use a
	// forward dependency between the new Tasks. Seq follows file order.
	data := strings.Replace(updateOriginal, `"spec":"first spec","touches":["core/store/","cmd/theora/"]`, `"spec":"narrowed","touches":["core/graph/"],"allowed":["core/graph/"]`, 1)
	data = addUpdateTask(data, strings.Replace(updateAdded, `"b"`, `"d"`, 1))
	data = addUpdateTask(data, `{"id":"d","title":"d","spec":"spec","touches":["docs/d.go"],"allowed":["docs/"],"deps":["b"]}`)
	count, err := s.UpdateGoal(ctx, []byte(data), "human")
	if err != nil || count != 4 {
		t.Fatalf("linked additions: count=%d err=%v", count, err)
	}
	for i, id := range []string{"c", "d"} {
		task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: id})
		if err != nil || task.Status != graph.Pending || task.Seq != oldReview.Seq+i+1 {
			t.Fatalf("file order/state: %+v %v", task, err)
		}
	}
	review, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
	if err != nil || !reflect.DeepEqual(review.Touches, []string{"core/graph/", "core/store/", "docs/d.go", "docs/new.go"}) || !reflect.DeepEqual(review.Allowed, []string{"core/graph/", "core/store/", "docs/", "docs/new.go"}) {
		t.Fatalf("final scopes not used: %+v %v", review, err)
	}
	checkAddedReviewEdges(t, s, "a", "b", "c", "d")
	edges, err := s.Edges(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range edges {
		if edge.From == "d" && edge.To == "c" {
			return
		}
	}
	t.Fatal("new Task dependency was not inserted")
}

func TestGoalUpdateTaskAdditionWriteFailure(t *testing.T) {
	for _, trigger := range []string{
		`CREATE TRIGGER fail_added_task BEFORE INSERT ON tasks WHEN NEW.id='c' BEGIN SELECT RAISE(ABORT,'insert failed'); END`,
		`CREATE TRIGGER fail_added_edge BEFORE INSERT ON task_edges WHEN NEW.from_task='c' BEGIN SELECT RAISE(ABORT,'edge failed'); END`,
		`CREATE TRIGGER fail_review_update BEFORE UPDATE ON tasks WHEN NEW.id='goal-review' BEGIN SELECT RAISE(ABORT,'review update failed'); END`,
	} {
		t.Run(trigger, func(t *testing.T) {
			s := newStore(t)
			seedUpdateGoal(t, s)
			if _, err := s.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			before := goalUpdateSnapshot(t, s)
			data := addUpdateTask(strings.Replace(updateOriginal, "goal spec", "changed", 1), updateAdded)
			count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
			if err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("addition write failure partially applied: count=%d err=%v", count, err)
			}
		})
	}
}

func TestGoalUpdateRejectsTaskAddition(t *testing.T) {
	cases := []struct{ name, rule, task string }{
		{"review_started", "review_started", updateAdded},
		{"review_cycle", "cycle", strings.Replace(updateAdded, `"b"`, `"goal-review"`, 1)},
		{"deleted", "task_deleted", strings.Replace(updateAdded, `"b"`, `"a"`, 1)},
		{"missing_cross_goal", "missing_dependency", strings.Replace(updateAdded, `"b"`, `"other/missing"`, 1)},
		{"cross_cycle", "cycle", strings.Replace(updateAdded, `"b"`, `"other/x"`, 1)},
		{"cross_old", "", strings.Replace(updateAdded, `"b"`, `"other/x"`, 1)},
		{"cross_transitive_cycle", "cycle", strings.Replace(updateAdded, `"b"`, `"third/z"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			seedUpdateGoal(t, s)
			base := prepareAdditionCase(t, s, tc.name)
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(addUpdateTask(base, tc.task)), "human")
			if tc.rule == "" {
				if err != nil || count != 3 {
					t.Fatalf("allowed cross dep: count=%d err=%v", count, err)
				}
				checkAddedReviewEdges(t, s, "a", "b", "c")
				return
			}
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || invalid.Rule != tc.rule || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject atomically as %s: count=%d err=%v", tc.rule, count, err)
			}
		})
	}
}

func prepareAdditionCase(t *testing.T, s *Store, name string) string {
	base := updateOriginal
	switch name {
	case "review_started":
		// A historical interrupted review also prevents additions.
		if _, err := s.db.Exec(`INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES('g','goal-review',0,0,'goal_review','interrupted','2026-10-14T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
	case "deleted":
		base = strings.Replace(base, `{"id":"b","title":"second","spec":"second spec","touches":["core/store/"],"deps":["a"]},`, "", 1)
		base = strings.Replace(base, `"deps":["a","b"]`, `"deps":["a"]`, 1)
	case "cross_cycle", "cross_old", "cross_transitive_cycle":
		dep := "g/goal-review"
		if name == "cross_old" {
			ref := graph.TaskRef{GoalID: "g", ID: "a"}
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
			dep = "g/a"
		}
		seedTaskAddition(t, s, `{"id":"other","title":"other","spec":"spec","tasks":[{"id":"x","title":"x","spec":"spec","touches":["other/"],"deps":["`+dep+`"]}]}`)
		if name == "cross_transitive_cycle" {
			seedTaskAddition(t, s, `{"id":"third","title":"third","spec":"spec","tasks":[{"id":"z","title":"z","spec":"spec","touches":["third/"],"deps":["other/x"]}]}`)
		}
	}
	// Purpose changes must also roll back when task addition is rejected.
	return strings.Replace(base, "goal spec", "changed goal spec", 1)
}

func TestGoalUpdateAddsPrerequisiteToOpenTask(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		t.Run(fmt.Sprint(blocked), func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			a := seedUpdateGoal(t, s)
			b := graph.TaskRef{GoalID: "g", ID: "b"}
			if blocked {
				if _, err := s.CloseGoal(ctx, "g", "needs prior work", "human"); err != nil {
					t.Fatal(err)
				}
				if err := s.Retry(ctx, a, "human"); err != nil {
					t.Fatal(err)
				}
			}
			before, err := s.Task(ctx, b)
			if err != nil {
				t.Fatal(err)
			}
			run := actionRun(t, s, b, "implement", "")
			data := strings.Replace(updateOriginal, `"deps":["a"]`, `"deps":["a","p"]`, 1)
			data = addUpdateTask(data, `{"id":"p","title":"prior work","spec":"prior spec","touches":["core/store/"]}`)
			count, err := s.UpdateGoal(ctx, []byte(data), "human")
			if err != nil || count != 3 {
				t.Fatalf("add prerequisite: count=%d err=%v", count, err)
			}
			after, err := s.Task(ctx, b)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("update changed lifecycle/reason: before=%+v after=%+v err=%v", before, after, err)
			}
			checkPrerequisiteAction(t, s, run, "p")
			t.Run("unchanged", func(t *testing.T) {
				snapshot := goalUpdateSnapshot(t, s)
				if count, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || count != 0 || snapshot != goalUpdateSnapshot(t, s) {
					t.Fatalf("prerequisite no-op: count=%d err=%v", count, err)
				}
			})
			moveTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
			if blocked {
				if err := s.Retry(ctx, b, "human"); err != nil {
					t.Fatal(err)
				}
				pending, err := s.Task(ctx, b)
				if err != nil || pending.Status != graph.Pending || pending.BlockedReason != "" {
					t.Fatalf("retry must wait: %+v %v", pending, err)
				}
			}
			checkPrerequisiteReady(t, s, b, false)
			p := graph.TaskRef{GoalID: "g", ID: "p"}
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, p, graph.Event{Kind: graph.AttemptMerged, Commit: "p-commit"})
			checkPrerequisiteReady(t, s, b, true)
		})
	}
}

func checkPrerequisiteAction(t *testing.T, s *Store, run int64, dep string) {
	events, err := s.Events(context.Background(), run)
	if err != nil || len(events) != 1 || events[0].Kind != "note" {
		t.Fatalf("prerequisite action: %+v %v", events, err)
	}
	var note struct {
		Action struct {
			By, Action string
			Changed    struct{ Task struct{ Deps []string } }
		} `json:"operator_action"`
	}
	if err := json.Unmarshal([]byte(events[0].Payload), &note); err != nil || note.Action.Action != "update_goal" || note.Action.By != "human" || !reflect.DeepEqual(note.Action.Changed.Task.Deps, []string{dep}) {
		t.Fatalf("changed.task.deps: %s %v", events[0].Payload, err)
	}
}

func checkPrerequisiteReady(t *testing.T, s *Store, ref graph.TaskRef, want bool) {
	ctx := context.Background()
	goals, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []graph.Task
	var edges []graph.Edge
	for _, goal := range goals {
		part, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, part...)
		links, err := s.Edges(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, edge := range links {
			if edge.GoalID == goal.ID {
				edges = append(edges, edge)
			}
		}
	}
	found := false
	for _, ready := range graph.Ready(tasks, edges) {
		if ready.GoalID == ref.GoalID && ready.ID == ref.ID {
			found = true
		}
	}
	if done, err := s.DependenciesDone(ctx, ref); err != nil || done != want || found != want {
		t.Fatalf("%s/%s: DependenciesDone=%v graph.Ready=%v want=%v err=%v", ref.GoalID, ref.ID, done, found, want, err)
	}
}

func TestGoalUpdateRejectsPrerequisiteChange(t *testing.T) {
	for _, state := range []graph.Status{graph.ReadyStatus, graph.Running, graph.Paused, graph.Done} {
		t.Run(string(state), func(t *testing.T) {
			s := newStore(t)
			ref := seedUpdateGoal(t, s)
			if state != graph.ReadyStatus {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			}
			if state == graph.Paused {
				if _, err := s.db.Exec("INSERT INTO run_control(id,mode,execution_contract) VALUES(1,'running',1)"); err != nil {
					t.Fatal(err)
				}
				moveTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
			}
			if state == graph.Done {
				moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "a-commit"})
			}
			data := strings.Replace(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","deps":["p"]`, 1)
			data = addUpdateTask(data, `{"id":"p","title":"prior work","spec":"prior spec","touches":["docs/p"]}`)
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || invalid.Rule != "deps_changed" || !strings.Contains(invalid.Detail, "a (") || !strings.Contains(invalid.Detail, string(state)) || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject %s atomically: count=%d err=%v", state, count, err)
			}
		})
	}
	for _, kind := range []string{"review", "removal"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			seedUpdateGoal(t, s)
			addGoalText(t, s, `{"id":"other","title":"other","spec":"spec","tasks":[{"id":"p","title":"prior","spec":"spec","touches":["docs/p"]}]}`)
			data := strings.Replace(updateOriginal, `"deps":["a"]`, `"deps":[]`, 1)
			if kind == "review" {
				data = strings.Replace(updateOriginal, `"deps":["a","b"]`, `"deps":["a","b","other/p"]`, 1)
			}
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(data), "human")
			var invalid *graph.SpecError
			if !errors.As(err, &invalid) || invalid.Rule != "deps_changed" || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("must reject %s atomically: count=%d err=%v", kind, count, err)
			}
			if kind == "review" && (!strings.Contains(invalid.Detail, "goal-review") || !strings.Contains(invalid.Detail, "pending")) {
				t.Fatalf("review detail: %s", invalid.Detail)
			}
		})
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
