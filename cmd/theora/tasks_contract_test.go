package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseGoalAddIsAllOrNothing(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	path := filepath.Join(dir, "goal.json")
	for _, task := range []string{
		`{"id":"Bad","title":"bad","spec":"bad","touches":["bad.txt"]}`,
		`{"id":"t2","title":"bad","spec":"bad","touches":["bad.txt"],"deps":["missing"]}`,
		`{"id":"t1","title":"duplicate","spec":"bad","touches":["bad.txt"]}`,
	} {
		writeTestFile(t, path, `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"valid","spec":"spec","touches":["t1.txt"]},`+task+`]}`)
		code, _, stderr := invoke(t, dir, "goal", "add", path)
		goals, err := s.Goals(context.Background())
		if code != 2 || len(goals) != 0 || err != nil || strings.Contains(stderr, "width:") {
			t.Fatalf("invalid goal: %d %s; goals=%v err=%v", code, stderr, goals, err)
		}
	}
	writeTestFile(t, path, `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"valid","spec":"spec","touches":["t1.txt"]},{"id":"t2","title":"second","spec":"spec","touches":["t2.txt"],"deps":["t1"]}]}`)
	code, _, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "add", path)
	if code != 0 || !strings.Contains(stderr, "WARN Goal g width: tasks 2 chain 2 start 1 review-deps 0\n") {
		t.Fatalf("valid goal: %d %s", code, stderr)
	}
	code, _, stderr = invoke(t, dir, "goal", "add", path)
	tasks, err := s.Tasks(context.Background(), "g")
	if code != 1 || err != nil || len(tasks) != 3 || tasks[0].ID != "goal-review" || tasks[1].Status != graph.ReadyStatus || tasks[2].Status != graph.Pending || strings.Contains(stderr, "width:") {
		t.Fatalf("duplicate/atomic graph: %d %v %v; %s", code, tasks, err, stderr)
	}
	t.Run("console registration", func(t *testing.T) {
		checkConsoleGoalAdd(t, readFileString(t, path), tasks)
	})
	t.Run("independent tasks", func(t *testing.T) {
		writeTestFile(t, path, `{"id":"wide","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"first","spec":"spec","touches":["t1.txt"]},{"id":"t2","title":"second","spec":"spec","touches":["t2.txt"]}]}`)
		code, _, stderr := invoke(t, dir, "goal", "add", path)
		if code != 0 || !strings.Contains(stderr, "Goal wide width: tasks 2 chain 1 start 2 review-deps 0\n") || strings.Contains(stderr, "WARN Goal wide width:") {
			t.Fatalf("independent goal: %d %s", code, stderr)
		}
	})
}

func caseGoalCloseMarksRemainingTasks(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"done","title":"done","spec":"spec","touches":["done.txt"]},{"id":"blocked","title":"blocked","spec":"spec","touches":["blocked.txt"]},{"id":"ready","title":"ready","spec":"spec","touches":["ready.txt"]},{"id":"pending","title":"pending","spec":"spec","touches":["pending.txt"],"deps":["blocked"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := func(id string) graph.TaskRef { return graph.TaskRef{GoalID: "g", ID: id} }
	transitionTask(t, s, ref("done"), graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref("done"), graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	transitionTask(t, s, ref("blocked"), graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref("blocked"), graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	transitionTask(t, s, ref("ready"), graph.Event{Kind: graph.AttemptStarted})
	t.Run("running refuses atomically", func(t *testing.T) {
		before, err := s.Tasks(ctx, "g")
		if err != nil {
			t.Fatal(err)
		}
		code, out, stderr := invoke(t, dir, "goal", "close", "g", "replaced")
		after, err := s.Tasks(ctx, "g")
		if code != 1 || out != "" || !strings.Contains(stderr, "running task") || err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("running close: %d %q %s; after=%+v err=%v", code, out, stderr, after, err)
		}
	})
	transitionTask(t, s, ref("ready"), graph.Event{Kind: graph.Reset})
	before, err := s.Tasks(ctx, "g")
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "close", "g", "replaced by g2")
	after, err := s.Tasks(ctx, "g")
	if code != 0 || out != "Closed 4 tasks\n" || stderr != "" || err != nil || len(after) != len(before) {
		t.Fatalf("close: %d %q %s; tasks=%+v err=%v", code, out, stderr, after, err)
	}
	for i, task := range before {
		if task.Status != graph.Done {
			task.Status, task.BlockedReason = graph.Blocked, "closed: replaced by g2"
		}
		if !reflect.DeepEqual(task, after[i]) {
			t.Fatalf("task %s: %+v, want %+v", task.ID, after[i], task)
		}
	}
	t.Run("status displays closed", func(t *testing.T) {
		code, out, stderr := invoke(t, dir, "status", "g")
		out = strings.SplitN(out, "\n", 3)[2]
		fields := strings.Fields(out)
		if code != 0 || len(fields) < 10 || fields[7] != "G-4" || fields[8] != "g" || fields[9] != "closed" || stderr != "" {
			t.Fatalf("closed status: %d %q %s", code, out, stderr)
		}
	})
}

func caseGoalUpdateCommand(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	cwd := t.TempDir()
	path := filepath.Join(cwd, "goal.json")
	data := `{"id":"g","goal":{"title":"new goal","spec":"new goal spec"},"update":[{"id":"t","title":"new task","spec":"new task spec","touches":["t.txt"]}]}`
	writeTestFile(t, path, data)
	code, out, stderr := invoke(t, cwd, "--project", dir, "goal", "update", "goal.json")
	task, err := s.Task(context.Background(), ref)
	if code != 0 || out != "Updated 2 items\n" || stderr != "" || err != nil || task.Spec != "new task spec" || task.Title != "new task" {
		t.Fatalf("goal update: %d %q %s; task=%+v err=%v", code, out, stderr, task, err)
	}
	t.Run("no-op", func(t *testing.T) {
		code, out, stderr := invoke(t, cwd, "--project", dir, "goal", "update", "goal.json")
		if code != 0 || out != "Updated 0 items\n" || stderr != "" {
			t.Fatalf("no-op: %d %q %s", code, out, stderr)
		}
	})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	t.Run("invalid updates", func(t *testing.T) {
		for _, invalid := range []string{
			strings.Replace(data, `"id":"g"`, `"id":"unknown"`, 1),
			`{"id":"g","add":[{"id":"added","title":"added","spec":"added","touches":["added.txt"]}]}`,
			`{"id":"g","tasks":[]}`,
			strings.Replace(data, "new task spec", "changed done task", 1),
			strings.Replace(data, `"title":"new task"`, `"title":"changed done title"`, 1),
			strings.Replace(data, `"touches":["t.txt"]`, `"touches":["core/store/"]`, 1),
			strings.Replace(data, `"title":"new task"`, `"add_deps":["t"],"title":"new task"`, 1),
			`{bad json}`,
		} {
			writeTestFile(t, path, invalid)
			code, out, stderr := invoke(t, cwd, "--project", dir, "goal", "update", "goal.json")
			if code != 2 || out != "" || stderr == "" {
				t.Fatalf("invalid update: %d %q %s", code, out, stderr)
			}
		}
	})
	t.Run("missing file", func(t *testing.T) {
		code, out, stderr := invoke(t, cwd, "--project", dir, "goal", "update", "missing.json")
		if code != 1 || out != "" || !strings.Contains(stderr, "read goal") {
			t.Fatalf("missing file: %d %q %s", code, out, stderr)
		}
	})
}

func caseTaskCommandsUseTransactionsWithoutFileLock(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		command string
		failure graph.Failure
		attempt int
	}{
		{"reopen", graph.GateFailed, 0},
	} {
		t.Run(tc.command+"/"+string(tc.failure), func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			id := seedRun(t, s, "implement", 1)
			if err := s.FinishRun(context.Background(), id, "failed", tc.failure, `{}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: tc.failure, MaxAttempts: 1})
			transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
			path := filepath.Join(dir, ".theora", "data", "task.lock")
			writeTestFile(t, path, "unused\n")
			args := []string{"task", tc.command, "g/t"}
			code, _, stderr := invoke(t, dir, args...)
			t.Run("successful transition", func(t *testing.T) {
				task, err := s.Task(context.Background(), ref)
				if code != 0 || stderr != "" || err != nil || task.Status != graph.ReadyStatus || task.Attempt != tc.attempt {
					t.Fatalf("task command: %d %s %+v %v", code, stderr, task, err)
				}
			})
			t.Run("operator note", func(t *testing.T) {
				events, err := s.Events(context.Background(), id)
				if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) || !strings.Contains(events[0].Payload, `"action":"reopen"`) {
					t.Fatalf("operator note: %+v %v", events, err)
				}
			})
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "unused\n" {
				t.Fatalf("unused file changed: %q %v", data, err)
			}
			code, _, stderr = invoke(t, dir, args...)
			if code != 1 || !strings.Contains(stderr, "task transition not allowed") {
				t.Fatalf("second command: %d %s", code, stderr)
			}
			events, err := s.Events(context.Background(), id)
			if err != nil || len(events) != 1 {
				t.Fatalf("refusal left a note: %+v %v", events, err)
			}
		})
	}
}

func caseTaskReopenStates(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		state                graph.Status
		closed, dependencies bool
		want                 graph.Status
	}{
		{"closed without run", graph.ReadyStatus, true, false, graph.ReadyStatus},
		{"closed waiting", graph.Pending, true, true, graph.Pending},
		{"ready", graph.ReadyStatus, false, false, ""},
		{"pending", graph.Pending, false, true, ""},
		{"running", graph.Running, false, false, ""},
		{"done", graph.Done, false, false, ""},
		{"paused", graph.Paused, false, false, ""},
		{"failed", graph.Blocked, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := projectStore(t)
			data := `{"id":"g","title":"g","spec":"g","tasks":[{"id":"t","title":"t","spec":"t","touches":["t.txt"]}]}`
			if tc.dependencies {
				data = `{"id":"g","title":"g","spec":"g","tasks":[{"id":"pre","title":"pre","spec":"pre","touches":["pre.txt"]},{"id":"t","title":"t","spec":"t","touches":["t.txt"],"deps":["pre"]}]}`
			}
			addSeqGoal(t, s, data)
			ref := graph.TaskRef{GoalID: "g", ID: "t"}
			switch tc.state {
			case graph.Running, graph.Done, graph.Paused, graph.Blocked:
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			}
			switch tc.state {
			case graph.Done:
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "published"})
			case graph.Paused:
				transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
			case graph.Blocked:
				transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
			}
			if tc.closed {
				transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
			}
			before, err := s.Task(t.Context(), ref)
			designOK(t, err)
			code, out, stderr := invoke(t, dir, "task", "reopen", "g/t")
			after, err := s.Task(t.Context(), ref)
			designOK(t, err)
			if tc.want == "" {
				if code != 1 || out != "" || !strings.Contains(stderr, "task transition not allowed") || !reflect.DeepEqual(before, after) {
					t.Fatal(code, out, stderr, before, after)
				}
			} else if !reflect.DeepEqual([]any{code, out, stderr, after.Status, after.Attempt, after.BlockedReason}, []any{0, "", "", tc.want, 0, ""}) {
				t.Fatal(code, out, stderr, after)
			}
		})
	}
}

func newRunRequest(t *testing.T, s *store.Store, ref graph.TaskRef, argv []string, reason string) (int64, string) {
	id := seedRun(t, s, "maestro", 1)
	ctx := context.Background()
	payload, err := json.Marshal(map[string]any{"run_request": map[string]any{"argv": argv, "reason": reason, "by": "maestro", "maestro_run": id}})
	if err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) < 2 {
		t.Fatal(runs, err)
	}
	blocking := runs[len(runs)-2].ID
	if err := s.AppendEvent(ctx, blocking, "note", string(payload), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","to":"human","reason":"approve command"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return blocking, string(payload)
}

func projectStore(t *testing.T) (string, *store.Store) {
	dir := t.TempDir()
	configProject(t, dir)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return dir, s
}

func seedRun(t *testing.T, s *store.Store, stage string, round int) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: round, Stage: stage, StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedTask(t *testing.T, s *store.Store) graph.TaskRef {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: "g", ID: "t"}
}

func transitionTask(t *testing.T, s *store.Store, ref graph.TaskRef, ev graph.Event) {
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := graph.Next(task, ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTransition(context.Background(), ref, tr, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
