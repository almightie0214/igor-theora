package main

import (
	"context"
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
	// Valid registration and invalid rejection need no Git or gh executable.
	t.Setenv("PATH", t.TempDir())
	path := filepath.Join(dir, "goal.json")
	for _, card := range []string{
		`{"id":"G-1","title":"goal","spec":"spec","tasks":[{"title":"valid","spec":"spec","touches":["t1.txt"]}]}`,
		`{"title":"goal","spec":"spec","tasks":[{"title":"valid","spec":"spec","touches":["t1.txt"]},{"id":"T-2","title":"bad","spec":"bad","touches":["bad.txt"]}]}`,
		`{"title":"goal","spec":"spec","tasks":[{"title":"valid","spec":"spec","touches":["t1.txt"]},{"title":"bad","spec":"bad","touches":["bad.txt"],"deps":["missing"]}]}`,
		`{"title":"goal","spec":"spec","tasks":[{"title":"valid","spec":"spec","touches":["t1.txt"]},{"title":"bad","spec":"bad","touches":["bad.txt"],"deps":["9"]}]}`,
	} {
		writeTestFile(t, path, card)
		code, _, stderr := invoke(t, dir, "goal", "add", path)
		goals, err := s.Goals(context.Background())
		if code != 2 || len(goals) != 0 || err != nil || strings.Contains(stderr, "width:") {
			t.Fatalf("invalid goal: %d %s; goals=%v err=%v", code, stderr, goals, err)
		}
	}
	writeTestFile(t, path, `{"title":"goal","spec":"spec","design":`+string(mustJSON(t, strings.Repeat("가", 24*1024)))+`,"tasks":[{"title":"valid","spec":"spec","touches":["t1.txt"]},{"title":"second","spec":"spec","touches":["t2.txt"],"deps":["1"]}]}`)
	code, _, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "add", path)
	if code != 0 || !strings.Contains(stderr, "WARN Goal G-1 width: tasks 2 chain 2 start 1 review-deps 0\n") {
		t.Fatalf("valid goal: %d %s", code, stderr)
	}
	t.Run("local card", func(t *testing.T) {
		goal, err := s.Goal(context.Background(), "G-1")
		if err != nil || goal.Issue != 0 {
			t.Fatal(goal, err)
		}
	})
	tasks, err := s.Tasks(context.Background(), "G-1")
	if err != nil || len(tasks) != 3 {
		t.Fatalf("atomic graph: %v %v", tasks, err)
	}
	checkGoalAddAtomicTasks(t, tasks)
	t.Run("console registration", func(t *testing.T) {
		checkConsoleGoalAdd(t, readFileString(t, path), tasks)
	})
	t.Run("independent tasks", func(t *testing.T) {
		writeTestFile(t, path, `{"title":"wide","spec":"spec","tasks":[{"title":"first","spec":"spec","touches":["t1.txt"]},{"title":"second","spec":"spec","touches":["t2.txt"]}]}`)
		code, _, stderr := invoke(t, dir, "goal", "add", path)
		if code != 0 || !strings.Contains(stderr, "Goal G-2 width: tasks 2 chain 1 start 2 review-deps 0\n") || strings.Contains(stderr, "WARN Goal G-2 width:") {
			t.Fatalf("independent goal: %d %s", code, stderr)
		}
	})
}

func checkGoalAddAtomicTasks(t *testing.T, tasks []graph.Task) {
	t.Helper()
	got := []any{tasks[0].ID, tasks[0].Status, tasks[1].ID, tasks[1].Status, tasks[2].ID, tasks[2].GoalReview}
	want := []any{"T-1", graph.ReadyStatus, "T-2", graph.Pending, "T-3", true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("atomic graph: %v", tasks)
	}
}

func caseGoalCloseMarksRemainingTasks(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(`{"title":"goal","spec":"spec","tasks":[{"title":"done","spec":"spec","touches":["done.txt"]},{"title":"blocked","spec":"spec","touches":["blocked.txt"]},{"title":"ready","spec":"spec","touches":["ready.txt"]},{"title":"pending","spec":"spec","touches":["pending.txt"],"deps":["2"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RegisterGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := func(id string) graph.TaskRef { return graph.TaskRef{GoalID: "G-1", ID: id} }
	transitionTask(t, s, ref("T-1"), graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref("T-1"), graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
	transitionTask(t, s, ref("T-2"), graph.Event{Kind: graph.AttemptStarted})
	compareSQL(t, compareDB(t, dir), "UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?", string(graph.GateFailed), "G-1", "T-2")
	transitionTask(t, s, ref("T-3"), graph.Event{Kind: graph.AttemptStarted})
	t.Run("running refuses atomically", func(t *testing.T) {
		before, err := s.Tasks(ctx, "G-1")
		if err != nil {
			t.Fatal(err)
		}
		code, out, stderr := invoke(t, dir, "goal", "close", "G-1", "replaced")
		after, err := s.Tasks(ctx, "G-1")
		if code != 1 || out != "" || !strings.Contains(stderr, "running task") || err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("running close: %d %q %s; after=%+v err=%v", code, out, stderr, after, err)
		}
	})
	transitionTask(t, s, ref("T-3"), graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted})
	before, err := s.Tasks(ctx, "G-1")
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "close", "G-1", "replaced by G-2")
	after, err := s.Tasks(ctx, "G-1")
	if code != 0 || out != "Closed 4 tasks\n" || stderr != "" || err != nil || len(after) != len(before) {
		t.Fatalf("close: %d %q %s; tasks=%+v err=%v", code, out, stderr, after, err)
	}
	for i, task := range before {
		if task.Status != graph.Done {
			task.Status, task.BlockedReason = graph.Blocked, "closed: replaced by G-2"
		}
		if !reflect.DeepEqual(task, after[i]) {
			t.Fatalf("task %s: %+v, want %+v", task.ID, after[i], task)
		}
	}
	t.Run("status displays closed", func(t *testing.T) {
		code, out, stderr := invoke(t, dir, "status", "G-1")
		out = strings.SplitN(out, "\n", 3)[2]
		fields := strings.Fields(out)
		if code != 0 || len(fields) < 10 || fields[7] != "G-1" || fields[8] != "goal" || fields[9] != "closed" || stderr != "" {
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
	data := `{"id":"G-1","goal":{"title":"new goal","spec":"new goal spec"},"update":[{"id":"T-1","title":"new task","spec":"new task spec","touches":["t.txt"]}]}`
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
			strings.Replace(data, `"id":"G-1"`, `"id":"G-99"`, 1),
			`{"id":"G-1","add":[{"title":"added","spec":"added","touches":["added.txt"]}]}`,
			`{"id":"G-1","tasks":[]}`,
			strings.Replace(data, "new task spec", "changed done task", 1),
			strings.Replace(data, `"title":"new task"`, `"title":"changed done title"`, 1),
			strings.Replace(data, `"touches":["t.txt"]`, `"touches":["core/store/"]`, 1),
			strings.Replace(data, `"title":"new task"`, `"add_deps":["T-1"],"title":"new task"`, 1),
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
			if err := s.FinishRun(context.Background(), id, "failed", tc.failure, `{}`, time.Now()); err != nil {
				t.Fatal(err)
			}
			compareSQL(t, compareDB(t, dir), "UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?", string(tc.failure), ref.GoalID, ref.ID)
			transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
			path := filepath.Join(dir, ".theora", "data", "task.lock")
			writeTestFile(t, path, "unused\n")
			args := []string{"task", tc.command, "G-1/T-1"}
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
			data := `{"title":"g","spec":"g","tasks":[{"title":"t","spec":"t","touches":["t.txt"]}]}`
			ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
			if tc.dependencies {
				data = `{"title":"g","spec":"g","tasks":[{"title":"pre","spec":"pre","touches":["pre.txt"]},{"title":"t","spec":"t","touches":["t.txt"],"deps":["1"]}]}`
				ref = graph.TaskRef{GoalID: "G-1", ID: "T-2"}
			}
			addSeqGoal(t, s, data)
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
				compareSQL(t, compareDB(t, dir), "UPDATE tasks SET status='blocked',blocked_reason=? WHERE goal_id=? AND id=?", string(graph.GateFailed), ref.GoalID, ref.ID)
			}
			if tc.closed {
				transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "replaced"})
			}
			before, err := s.Task(t.Context(), ref)
			designOK(t, err)
			code, out, stderr := invoke(t, dir, "task", "reopen", ref.GoalID+"/"+ref.ID)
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
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: round, Stage: stage, StartedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedTask(t *testing.T, s *store.Store) graph.TaskRef {
	goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(`{"title":"goal","spec":"spec","tasks":[{"title":"task","spec":"spec","touches":["t.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	created, createdTasks, err := s.RegisterGoal(context.Background(), goal, tasks, edges)
	if err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: created.ID, ID: createdTasks[0].ID}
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
