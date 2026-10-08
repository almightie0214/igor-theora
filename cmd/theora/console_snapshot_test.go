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
	for _, tc := range []releaseStatusCase{
		{name: "fix", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`},
		{name: "head_moved", status: "succeeded", result: `{"head_moved":true}`},
		{name: "fix_limit", status: "succeeded", result: `{"fix_limit":true}`},
		{name: "failed", status: "failed", failure: "release_failed", result: `{}`},
		{name: "merged", status: "succeeded", result: `{"merged_commit":"0123456789abcdef"}`},
		{name: "nothing_to_release", status: "succeeded", result: `{"nothing_to_release":true}`},
		{name: "running", status: "running"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkConsoleRelease(t, tc) })
	}
}

func checkConsoleRelease(t *testing.T, tc releaseStatusCase) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "task-commit"})
	seedStatusRelease(t, s, tc)
	var d consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	if d.Release == nil || len(d.Tasks) != 0 || d.Counts["done"] != 1 {
		t.Fatalf("release in task rows: %+v", d)
	}
	want := 1
	if map[string]bool{"merged": true, "nothing_to_release": true, "running": true}[tc.name] {
		want = 0
	}
	if len(d.Inbox) != want {
		t.Fatal(d.Inbox)
	}
	if want == 1 && d.Inbox[0]["kind"] != "release" {
		t.Fatal(d.Inbox)
	}
	if tc.name == "fix" && (d.Release["detail"] != "fix-7-1" || d.Inbox[0]["url"] != "https://example.test/pull/7") {
		t.Fatal(d)
	}
	if tc.name == "merged" && d.Release["detail"] != "0123456789ab" {
		t.Fatal(d.Release)
	}
}

func TestConsoleTaskDepsAndStage(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"Goal","spec":"spec","tasks":[{"id":"a","title":"A","spec":"spec"},{"id":"b","title":"B","spec":"spec"},{"id":"c","title":"C","spec":"spec","deps":["a","b"]}]}`))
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
	if len(d.Tasks) != 2 {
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
	if !strings.Contains(text, `"after":["c"]`) || !strings.Contains(text, `"stage":"review"`) {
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
