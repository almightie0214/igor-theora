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

func newRunRequest(t *testing.T, s *store.Store, ref graph.TaskRef, argv []string, reason string) store.RunRequest {
	id := seedRun(t, s, "maestro", 1)
	ctx := context.Background()
	if err := s.RequestRun(ctx, ref, id, argv, reason, "maestro"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{"action":"escalate","to":"human","reason":"approve command"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	requests, err := s.RunRequests(ctx, ref)
	if err != nil || len(requests) == 0 {
		t.Fatal(requests, err)
	}
	return requests[len(requests)-1]
}

func TestTaskApproveCommand(t *testing.T) {
	for _, deny := range []bool{false, true} {
		t.Run(fmt.Sprint(deny), func(t *testing.T) {
			dir, s := projectStore(t)
			ref, _ := telegramAsked(t, s)
			request := newRunRequest(t, s, ref, []string{"go", "env", "GOOS"}, "check host")
			for _, seq := range []string{"0", "-1", "bad"} {
				if code, _, _ := invoke(t, dir, "task", "approve", "g/t", "--seq", seq); code != 2 {
					t.Fatal("invalid seq accepted", seq, code)
				}
			}
			code, out, stderr := invoke(t, dir, "task", "approve", "g/t")
			if code != 1 || stderr != "" || out != fmt.Sprintf("seq: %d\nargv: [\"go\",\"env\",\"GOOS\"]\ncheck host\n", request.Seq) {
				t.Fatal(code, out, stderr)
			}
			requests, err := s.RunRequests(context.Background(), ref)
			if err != nil || requests[0].Approval != nil {
				t.Fatal(requests, err)
			}
			args := []string{"task", "approve", "g/t", "--seq", fmt.Sprint(request.Seq)}
			if deny {
				args = append(args, "--deny")
			}
			if code, _, stderr := invoke(t, dir, args...); code != 0 {
				t.Fatal(code, stderr)
			}
			requests, err = s.RunRequests(context.Background(), ref)
			if err != nil || requests[0].Approval == nil || *requests[0].Approval == deny {
				t.Fatal(requests, err)
			}
			checkTaskApproveSeq(t, s, dir, ref, args)
		})
	}
}

// A new request after display/decision cannot be approved by the old seq.
func checkTaskApproveSeq(t *testing.T, s *store.Store, dir string, ref graph.TaskRef, args []string) {
	next := newRunRequest(t, s, ref, []string{"go", "version"}, "new request")
	if code, _, _ := invoke(t, dir, args...); code != 1 {
		t.Fatal("old seq applied twice", code)
	}
	requests, err := s.RunRequests(context.Background(), ref)
	if err != nil || requests[1].Seq != next.Seq || requests[1].Approval != nil {
		t.Fatal(requests, err)
	}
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

func writeTestFile(t *testing.T, path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGoalAddIsAllOrNothing(t *testing.T) {
	t.Parallel()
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
		if code != 2 || len(goals) != 0 || err != nil {
			t.Fatalf("invalid goal: %d %s; goals=%v err=%v", code, stderr, goals, err)
		}
	}
	writeTestFile(t, path, `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"valid","spec":"spec","touches":["t1.txt"]},{"id":"t2","title":"second","spec":"spec","touches":["t2.txt"],"deps":["t1"]}]}`)
	code, _, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "add", path)
	if code != 0 {
		t.Fatalf("valid goal: %d %s", code, stderr)
	}
	code, _, _ = invoke(t, dir, "goal", "add", path)
	tasks, err := s.Tasks(context.Background(), "g")
	if code != 1 || err != nil || len(tasks) != 3 || tasks[0].ID != "goal-review" || tasks[1].Status != graph.ReadyStatus || tasks[2].Status != graph.Pending {
		t.Fatalf("duplicate/atomic graph: %d %v %v", code, tasks, err)
	}
}

func TestGoalUpdateCommand(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	cwd := t.TempDir()
	path := filepath.Join(cwd, "goal.json")
	data := `{"id":"g","title":"new goal","spec":"new goal spec","tasks":[{"id":"t","title":"new task","spec":"new task spec","touches":["t.txt"]}]}`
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
			strings.TrimSuffix(data, "]}") + `,{"id":"added","title":"added","spec":"added","touches":["added.txt"]}]}`,
			data[:strings.Index(data, `"tasks":`)] + `"tasks":[]}`,
			strings.Replace(data, "new task spec", "changed done task", 1),
			strings.Replace(data, `"title":"new task"`, `"title":"changed done title"`, 1),
			strings.Replace(data, `"touches":["t.txt"]`, `"touches":["core/store/"]`, 1),
			strings.Replace(data, `"title":"new task"`, `"deps":["t"],"title":"new task"`, 1),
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

func TestGoalCloseMarksRemainingTasks(t *testing.T) {
	t.Parallel()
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
		out = strings.SplitN(out, "\n", 3)[2] // Skip control and engine lines.
		fields := strings.Fields(out)
		if code != 0 || len(fields) < 10 || fields[7] != "G-4" || fields[8] != "g" || fields[9] != "closed" || stderr != "" {
			t.Fatalf("closed status: %d %q %s", code, out, stderr)
		}
	})
}

func newPausedCloseProject(t *testing.T) (string, *store.Store) {
	dir, s := projectStore(t)
	ctx := context.Background()
	generation, err := s.ActivateExecution(ctx, filepath.Join(t.TempDir(), "before.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"a","title":"paused","spec":"spec","touches":["a"]},{"id":"ready","title":"ready","spec":"spec","touches":["r"]},{"id":"blocked","title":"blocked","spec":"spec","touches":["b"]},{"id":"done","title":"done","spec":"spec","touches":["d"]},{"id":"pending","title":"pending","spec":"spec","touches":["p"],"deps":["a"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "other"}, []graph.Task{{GoalID: "other", ID: "t", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"g", "other"} {
		generation, err = s.SelectExecution(ctx, store.ExecutionRequest{Scope: "goal", Action: "start", Target: target, ExpectedGeneration: generation})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "blocked", "done"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		switch id {
		case "a":
			transitionTask(t, s, ref, graph.Event{Kind: graph.UserStopped})
		case "blocked":
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
		case "done":
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
		}
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || control.Contract != 1 || control.AutoStart || control.Generation == 0 {
		t.Fatal(control, err)
	}
	return dir, s
}

func closeCLISelection(t *testing.T, s *store.Store) []store.TaskExecution {
	var states []store.TaskExecution
	for _, goal := range []string{"g", "other"} {
		tasks, err := s.Tasks(context.Background(), goal)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: goal, ID: task.ID})
			if err != nil {
				t.Fatal(err)
			}
			states = append(states, state)
		}
	}
	return states
}

func TestGoalClosePausedTasks(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		code         int
	}{
		{"success", "replaced", 0}, {"running", "replaced", 1}, {"empty", "", 2}, {"whitespace", " \t\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := newPausedCloseProject(t)
			ctx := context.Background()
			if tc.name == "running" {
				transitionTask(t, s, graph.TaskRef{GoalID: "g", ID: "ready"}, graph.Event{Kind: graph.AttemptStarted})
			}
			before, err := s.Tasks(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			selection := closeCLISelection(t, s)
			control, err := s.ExecutionControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			code, out, stderr := invoke(t, dir, "goal", "close", "g", tc.reason)
			if code != tc.code {
				t.Fatalf("close: %d %q %s, want exit %d", code, out, stderr, tc.code)
			}
			if tc.code == 0 {
				checkPausedCloseOutput(t, dir, out, stderr, before)
			} else if out != "" || stderr == "" {
				t.Fatal("missing refusal", out, stderr)
			}
			after, err := s.Tasks(ctx, "")
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("Tasks/attempt/done/other Goal changed unexpectedly", after, err)
			}
			next, err := s.ExecutionControl(ctx)
			if err != nil || next != control || !reflect.DeepEqual(selection, closeCLISelection(t, s)) {
				t.Fatal("execution selection/order/auto changed", next, err)
			}
		})
	}
}

func checkPausedCloseOutput(t *testing.T, dir, out, stderr string, tasks []graph.Task) {
	if out != "Closed 5 tasks\n" || stderr != "" {
		t.Fatal(out, stderr)
	}
	for i := range tasks {
		if tasks[i].GoalID == "g" && tasks[i].Status != graph.Done {
			tasks[i].Status, tasks[i].BlockedReason = graph.Blocked, "closed: replaced"
		}
	}
	checkPausedCloseStatus(t, dir)
}

func checkPausedCloseStatus(t *testing.T, dir string) {
	code, out, stderr := invoke(t, dir, "status", "g")
	if code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	lines := strings.SplitN(out, "\n", 3)
	if len(lines) != 3 {
		t.Fatal(out)
	}
	fields := strings.Fields(lines[2])
	if len(fields) < 10 || fields[8] != "g" || fields[9] != "closed" {
		t.Fatal("status does not display closed", out)
	}
}

func TestGoalCloseRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	for _, tc := range []struct {
		goal, reason string
		code         int
	}{
		{"missing", "replaced", 1}, {"g", "", 2}, {"g", " \t\n", 2}, {"", "replaced", 2},
	} {
		code, out, stderr := invoke(t, dir, "goal", "close", tc.goal, tc.reason)
		if code != tc.code || out != "" || stderr == "" {
			t.Fatalf("invalid close: %d %q %s", code, out, stderr)
		}
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != graph.ReadyStatus || task.BlockedReason != "" {
		t.Fatalf("invalid close changed task: %+v %v", task, err)
	}
}

func TestRetryOfClosedPendingTaskWaitsForDependencies(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"a","title":"a","spec":"spec","touches":["a.txt"]},{"id":"b","title":"b","spec":"spec","touches":["b.txt"],"deps":["a"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := invoke(t, dir, "goal", "close", "g", "replaced"); code != 0 {
		t.Fatalf("close: %d %s", code, stderr)
	}
	for _, tc := range []struct {
		id   string
		want graph.Status
	}{{"b", graph.Pending}, {"a", graph.ReadyStatus}} {
		if code, _, stderr := invoke(t, dir, "task", "retry", "g/"+tc.id); code != 0 {
			t.Fatalf("retry %s: %d %s", tc.id, code, stderr)
		}
		task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: tc.id})
		if err != nil || task.Status != tc.want || task.BlockedReason != "" {
			t.Fatalf("retry %s: %+v %v, want %s", tc.id, task, err, tc.want)
		}
	}
}

func TestRetryReopensClosedTask(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	if code, _, stderr := invoke(t, dir, "goal", "close", "g", "replaced"); code != 0 {
		t.Fatalf("close: %d %s", code, stderr)
	}
	code, _, stderr := invoke(t, dir, "task", "retry", "g/t")
	task, err := s.Task(context.Background(), ref)
	if code != 0 || stderr != "" || err != nil || task.Status != graph.ReadyStatus || task.Attempt != 0 || task.BlockedReason != "" {
		t.Fatalf("retry closed task: %d %s %+v %v", code, stderr, task, err)
	}
	code, out, stderr := invoke(t, dir, "status", "g")
	out = strings.SplitN(out, "\n", 3)[2] // Skip control and engine lines.
	fields := strings.Fields(out)
	if code != 0 || len(fields) < 10 || fields[7] != "G-4" || fields[8] != "g" || fields[9] != "open" || stderr != "" {
		t.Fatalf("reopened status: %d %q %s", code, out, stderr)
	}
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

func seedRun(t *testing.T, s *store.Store, stage string, round int) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: "t", Attempt: 1, Round: round, Stage: stage, StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTaskAnswerOnlyForNeedsInput(t *testing.T) {
	t.Parallel()
	for _, failure := range []graph.Failure{graph.NeedsInput, graph.GateFailed} {
		t.Run(string(failure), func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			id := seedRun(t, s, "implement", 1)
			if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: failure, Question: "Choose?", MaxAttempts: 1})
			code, _, stderr := invoke(t, dir, "task", "answer", "g/t", "Option A")
			task, err := s.Task(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			events, err := s.Events(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if failure != graph.NeedsInput {
				if code != 1 || task.Status != graph.Blocked || len(events) != 0 {
					t.Fatalf("invalid answer accepted: %d %s %+v %v", code, stderr, task, events)
				}
				return
			}
			if code != 0 || task.Status != graph.ReadyStatus || task.Attempt != 1 || len(events) != 1 {
				t.Fatalf("answer: %d %s %+v %v", code, stderr, task, events)
			}
			var payload map[string]map[string]string
			if err := json.Unmarshal([]byte(events[0].Payload), &payload); err != nil || payload["operator_answer"]["Question"] != "Choose?" || payload["operator_answer"]["Answer"] != "Option A" {
				t.Fatalf("operator answer schema: %s %v", events[0].Payload, err)
			}
		})
	}
}

func TestTaskCommandsUseTransactionsWithoutFileLock(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"answer", "retry"} {
		t.Run(command, func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			id := seedRun(t, s, "implement", 1)
			if err := s.FinishRun(context.Background(), id, "failed", graph.NeedsInput, `{}`, store.Usage{}, time.Now()); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose?", MaxAttempts: 1})
			path := filepath.Join(dir, ".theora", "data", "task.lock")
			writeTestFile(t, path, "unused\n")
			args := []string{"task", command, "g/t"}
			if command == "answer" {
				args = append(args, "Option A")
			}
			code, _, stderr := invoke(t, dir, args...)
			t.Run("successful transition", func(t *testing.T) {
				task, err := s.Task(context.Background(), ref)
				if code != 0 || stderr != "" || err != nil || task.Status != graph.ReadyStatus {
					t.Fatalf("task command: %d %s %+v %v", code, stderr, task, err)
				}
			})
			events, err := s.Events(context.Background(), id)
			if err != nil || len(events) != 1 || !strings.Contains(events[0].Payload, `"by":"human"`) {
				t.Fatalf("operator note: %+v %v", events, err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "unused\n" {
				t.Fatalf("unused file changed: %q %v", data, err)
			}
			code, _, stderr = invoke(t, dir, args...)
			if code != 1 || !strings.Contains(stderr, "task transition not allowed") {
				t.Fatalf("second command: %d %s", code, stderr)
			}
			events, err = s.Events(context.Background(), id)
			if err != nil || len(events) != 1 {
				t.Fatalf("refusal left a note: %+v %v", events, err)
			}
		})
	}
}

func TestTaskCommandErrorsDoNotCreateFileLock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args    []string
		code    int
		message string
	}{
		{[]string{"task", "retry", "missing/t"}, 1, "task not found"},
		{[]string{"task", "answer", "g/t", " "}, 2, "answer must not be empty"},
		{[]string{"task", "answer", "g/t", "Option A"}, 1, "needs_input task has no matching implement or merge run"},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			dir, s := projectStore(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose?", MaxAttempts: 1})
			code, _, stderr := invoke(t, dir, tc.args...)
			if code != tc.code || !strings.Contains(stderr, tc.message) {
				t.Fatalf("invalid task command succeeded: %d %s", code, stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "task.lock")); !os.IsNotExist(err) {
				t.Fatalf("task lock leaked: %v", err)
			}
			code, _, stderr = invoke(t, dir, "task", "retry", "g/t")
			task, err := s.Task(context.Background(), ref)
			if code != 0 || err != nil || task.Attempt != 0 || task.Status != graph.ReadyStatus {
				t.Fatalf("retry after error: %d %s %+v %v", code, stderr, task, err)
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "task.lock")); !os.IsNotExist(err) {
				t.Fatalf("successful retry leaked task lock: %v", err)
			}
		})
	}
}
