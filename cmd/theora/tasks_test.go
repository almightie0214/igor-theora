package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func projectStore(t *testing.T) (string, *store.Store) {
	dir := t.TempDir()
	code, _, stderr := invoke(t, dir, "init")
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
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
	dir, s := projectStore(t)
	path := filepath.Join(dir, "goal.json")
	for _, task := range []string{
		`{"id":"Bad","title":"bad","spec":"bad"}`,
		`{"id":"t2","title":"bad","spec":"bad","deps":["missing"]}`,
		`{"id":"t1","title":"duplicate","spec":"bad"}`,
	} {
		writeTestFile(t, path, `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"valid","spec":"spec"},`+task+`]}`)
		code, _, stderr := invoke(t, dir, "goal", "add", path)
		goals, err := s.Goals(context.Background())
		if code != 2 || len(goals) != 0 || err != nil {
			t.Fatalf("invalid goal: %d %s; goals=%v err=%v", code, stderr, goals, err)
		}
	}
	writeTestFile(t, path, `{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t1","title":"valid","spec":"spec"},{"id":"t2","title":"second","spec":"spec","deps":["t1"]}]}`)
	code, _, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "add", path)
	if code != 0 {
		t.Fatalf("valid goal: %d %s", code, stderr)
	}
	code, _, _ = invoke(t, dir, "goal", "add", path)
	tasks, err := s.Tasks(context.Background(), "g")
	if code != 1 || err != nil || len(tasks) != 2 || tasks[0].Status != graph.ReadyStatus || tasks[1].Status != graph.Pending {
		t.Fatalf("duplicate/atomic graph: %d %v %v", code, tasks, err)
	}
}

func seedTask(t *testing.T, s *store.Store) graph.TaskRef {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec"}]}`))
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

func TestTaskRetryResetsAttemptAndRejectsReady(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	code, _, _ := invoke(t, dir, "task", "retry", "g/t")
	if code != 1 {
		t.Fatal("ready task accepted retry")
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	code, _, stderr := invoke(t, dir, "task", "retry", "g/t")
	task, err := s.Task(context.Background(), ref)
	if code != 0 || err != nil || task.Attempt != 0 || task.Status != graph.ReadyStatus || strings.TrimSpace(stderr) != "" {
		t.Fatalf("retry: %d %s %+v %v", code, stderr, task, err)
	}
}
