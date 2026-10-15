package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleSnapshotInboxKinds(t *testing.T) {
	t.Parallel()
	for _, failure := range []graph.Failure{graph.NeedsInput, graph.GateFailed} {
		t.Run(string(failure), func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			impl := seedRun(t, s, "implement", 1)
			if err := s.FinishRun(context.Background(), impl, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Which branch?\nContext", MaxAttempts: 1})
			id := seedRun(t, s, "maestro", 1)
			if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","reason":"Human choice"}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			if err := s.AppendEvent(context.Background(), id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), `{"auth_paused":{"provider":"claude","since":"2026-01-01T00:00:00Z"},"push_failed":{"count":2}}`)
			d, err := consoleSnapshot(context.Background(), s, dir)
			if err != nil {
				t.Fatal(err)
			}
			kinds := []string{}
			for _, item := range d.Inbox {
				kinds = append(kinds, item["kind"].(string))
			}
			want := "blocked"
			if failure == graph.NeedsInput {
				want = "needs_input"
				if d.Inbox[0]["text"] != "Which branch?\nContext" {
					t.Fatal(d.Inbox)
				}
			}
			if !reflect.DeepEqual(kinds, []string{want, "maestro", "auth_paused", "push_failed"}) {
				t.Fatal(kinds)
			}
			if d.Inbox[1]["run"] != id {
				t.Fatal(d.Inbox[1])
			}
			if _, err := s.CloseGoal(context.Background(), "g", "closed", "human"); err != nil {
				t.Fatal(err)
			}
			d, err = consoleSnapshot(context.Background(), s, dir)
			if err != nil || len(d.Inbox) != 2 {
				t.Fatalf("closed goal inbox: %+v %v", d.Inbox, err)
			}
		})
	}
}

func TestConsoleTaskDepsAndStage(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"spec","tasks":[{"id":"a","title":"A","spec":"spec","touches":["a.txt"]},{"id":"b","title":"B","spec":"spec","touches":["b.txt"]},{"id":"c","title":"C","spec":"spec","touches":["c.txt"],"deps":["a","b"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	a, b := graph.TaskRef{GoalID: "g", ID: "a"}, graph.TaskRef{GoalID: "g", ID: "b"}
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, a, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	transitionTask(t, s, b, graph.Event{Kind: graph.AttemptStarted})
	for _, stage := range []string{"review", "maestro"} {
		if _, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "b", Attempt: 1, Round: 3, Stage: stage, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tasks) != 3 {
		t.Fatal(d.Tasks)
	}
	if d.Tasks[0]["stage"] != "review" || d.Tasks[0]["round"] != 3 || !reflect.DeepEqual(d.Tasks[1]["deps"], []string{"b"}) {
		t.Fatal(d.Tasks)
	}
	task, err := consoleTask(context.Background(), s, "g/c")
	if err != nil || !reflect.DeepEqual(task["before"], []string{"a", "b"}) {
		t.Fatalf("detail: %+v %v", task, err)
	}
	text := consoleGet(t, s, dir, "/api/task/g/b")
	if !strings.Contains(text, `"after":["c","goal-review"]`) || !strings.Contains(text, `"stage":"review"`) {
		t.Fatal(text)
	}
}

func TestConsoleDonePaginationIncludesClosed(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	tasks := []graph.Task{}
	for i := 0; i < 52; i++ {
		tasks = append(tasks, graph.Task{GoalID: "g", ID: fmt.Sprintf("t%02d", i), Title: fmt.Sprintf("Task %02d", i), Spec: "spec", Status: graph.ReadyStatus})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: "Goal", Spec: "spec"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks[:51] {
		ref := graph.TaskRef{GoalID: "g", ID: task.ID}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	}
	if _, err := s.CloseGoal(context.Background(), "g", "stop remaining", "human"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query        string
		count, total int
	}{{"", 50, 51}, {"?page=2", 1, 51}, {"?q=t00", 1, 1}, {"?page=9223372036854775807", 0, 51}} {
		var data struct {
			Rows  []struct{ Closed bool }
			Total int
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/done"+tc.query)), &data); err != nil {
			t.Fatal(err)
		}
		if len(data.Rows) != tc.count || data.Total != tc.total {
			t.Fatal(tc, data)
		}
		for _, row := range data.Rows {
			if !row.Closed {
				t.Fatal("closed badge missing")
			}
		}
	}
}

func TestConsoleGoalReviewRunning(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"spec","tasks":[{"id":"a","title":"A","spec":"spec","touches":["a.txt"]},{"id":"b","title":"B","spec":"spec","touches":["b.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "g", ID: "goal-review"}, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if _, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "a", Stage: "curate", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	check := func(status graph.Status, stage string, running, ready int) {
		d, err := consoleSnapshot(ctx, s, dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Tasks) != 1 {
			t.Fatalf("board: %+v", d.Tasks)
		}
		want := consoleRow{"id": "goal-review", "status": status, "stage": stage, "round": 0, "attempt": 0}
		checkConsoleTaskFields(t, d.Tasks[0], want)
		if d.Counts["running"] != running || d.Counts["ready"] != ready || d.Counts["done"] != 2 {
			t.Fatal(d.Counts)
		}
		row, err := consoleTask(ctx, s, "g/goal-review")
		if err != nil {
			t.Fatal(err)
		}
		checkConsoleTaskFields(t, row, want)
		stored, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "goal-review"})
		if err != nil || stored.Status != graph.ReadyStatus || stored.Attempt != 0 {
			t.Fatalf("stored Task: %+v %v", stored, err)
		}
		row, err = consoleTask(ctx, s, "g/a")
		if err != nil {
			t.Fatal(err)
		}
		checkConsoleTaskFields(t, row, consoleRow{"status": graph.Done, "stage": ""})
		if len(d.GraphTasks) != 2 {
			t.Fatal(d.GraphTasks)
		}
		for _, row := range d.GraphTasks {
			checkConsoleTaskFields(t, row, consoleRow{"status": graph.Done, "stage": ""})
		}
	}
	check(graph.ReadyStatus, "", 0, 1)
	id, _, err := s.StartGoalReviewRun(ctx, "g", "goal-review", store.DesignHash(goal.Design), time.Now())
	if err != nil || id == 0 {
		t.Fatalf("start Goal review: %d %v", id, err)
	}
	check(graph.Running, "goal_review", 1, 0)
	if err := s.FinishRun(ctx, id, "succeeded", "", `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(graph.ReadyStatus, "", 0, 1)
	if _, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "goal-review", Stage: "curate", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	check(graph.ReadyStatus, "", 0, 1)
	facts := consoleTextSection(t, mustConsoleAsset(t, "console.js"), "function taskFacts(", "async function refreshTask(")
	requireConsoleText(t, facts, "tell=task.status==='running' && task.stage!=='goal_review'", `compose.querySelector('[data-action="tell"]').hidden=!tell`)
	detail := consoleTextSection(t, mustConsoleAsset(t, "views.js"), "export function detailFacts(", "export function goalBoardTable(")
	requireConsoleText(t, detail, "task.status==='running' && task.stage", `<span class="chip mono">${esc(task.stage)} · r${esc(task.round)}</span>`)
	requireConsoleSequence(t, detail, "${badge(task.status)}", "${stage}", "attempt ${task.attempt??'—'}")
}

func checkConsoleTaskFields(t *testing.T, row, want consoleRow) {
	for key, value := range want {
		if row[key] != value {
			t.Fatalf("Task field %s: got %v, want %v (row: %+v)", key, row[key], value, row)
		}
	}
}

func TestConsoleEngineObservesParentWithoutChangingTextRun(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), fmt.Sprintf(`{"parent":{"pid":%d,"restarts":3,"last_exit":1}}`, os.Getpid()))
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if d.Engine["state"] != "running" || d.Engine["restarting"] != true || d.Engine["pid"] != os.Getpid() || uiRunState(dir) != "stopped" {
		t.Fatal(d.Engine)
	}
}
