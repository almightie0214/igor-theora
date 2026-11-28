package store

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func executionProject(t *testing.T) string { return filepath.Join(t.TempDir(), "core.sqlite3") }

func addExecutionGoal(t *testing.T, s *Store, count int) (string, []string) {
	t.Helper()
	var tasks []graph.Task
	var edges []graph.Edge
	for i := range count {
		ord := fmt.Sprintf("%d", i+1)
		status := graph.ReadyStatus
		if i > 0 {
			status = graph.Pending
			edges = append(edges, graph.Edge{From: fmt.Sprintf("%d", i), To: ord})
		}
		tasks = append(tasks, graph.Task{ID: ord, Title: ord, Spec: ord, Status: status, Touches: []string{"pkg/" + ord}})
	}
	created, assigned, err := s.RegisterGoal(context.Background(), graph.Goal{Title: "goal", Spec: "spec"}, tasks, edges)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(assigned))
	for i, task := range assigned {
		ids[i] = task.ID
	}
	return created.ID, ids
}

func executionState(t *testing.T, s *Store, goal, id string) TaskExecution {
	state, err := s.TaskExecution(context.Background(), graph.TaskRef{GoalID: goal, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func newExecutionStore(t *testing.T) (*Store, string) {
	path := executionProject(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, path
}

func executionCommand(t *testing.T, s *Store, generation int64, scope, action, target string) int64 {
	got, err := s.SelectExecution(context.Background(), ExecutionRequest{Scope: scope, Action: action, Target: target, ExpectedGeneration: generation})
	if err != nil || got != generation+1 {
		t.Fatalf("%s %s %s at %d: generation=%d, %v", scope, action, target, generation, got, err)
	}
	return got
}

func checkExecutionWakeReads(t *testing.T) {
	for _, row := range []struct {
		name       string
		goals, ids int
	}{
		{"OneGoalTenTasks", 1, 10},
		{"TenGoalsHundredTasks", 10, 10},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, path := newExecutionStore(t)
			ctx := context.Background()
			var firstTasks []graph.TaskRef
			for range row.goals {
				g, ids := addExecutionGoal(t, s, row.ids)
				firstTasks = append(firstTasks, graph.TaskRef{GoalID: g, ID: ids[0]})
			}
			if _, err := s.db.Exec(`UPDATE tasks SET spec=goal_id||'/'||id,brief='brief',allowed='["core/"]',checks='[["go","build"]]' WHERE goal_id NOT IN ` + reservedGoals); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetGoalPriority(ctx, []string{"G-1"}, 0); err != nil {
				t.Fatal(err)
			}
			if _, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id='T-2'; UPDATE tasks SET status='blocked',blocked_reason='closed: test' WHERE goal_id='G-1' AND id='T-3'`); err != nil {
				t.Fatal(err)
			}
			// A reserved Goal is in neither read, while a cross-Goal dependency on it stays with its owning Goal.
			if _, err := s.db.Exec("INSERT INTO task_edges VALUES('G-1',?,?,'T-1')", DesignGoal, DesignTask); err != nil {
				t.Fatal(err)
			}
			fullTasks, wantEdges := concatenatedGraph(t, s)
			wantTasks := make([]graph.Task, len(fullTasks))
			for i, task := range fullTasks {
				wantTasks[i] = listTask(task)
			}
			wantRuns := executionRunningRunsFixture(t, s, firstTasks)
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			tasks, edges, err := s.Graph(ctx)
			if err != nil || *statements != 2 {
				t.Fatalf("Graph reads %d statements for %d goals: %v", *statements, row.goals, err)
			}
			if !reflect.DeepEqual(tasks, wantTasks) || !reflect.DeepEqual(edges, wantEdges) {
				t.Fatalf("Graph does not match concatenated Goals/Tasks/Edges: %d/%d tasks, %d/%d edges",
					len(tasks), len(wantTasks), len(edges), len(wantEdges))
			}
			checkExecutionConsoleReads(t, s, statements, tasks, edges)
			*statements = 0
			runs, err := s.RunningRuns(ctx)
			if err != nil || *statements != 1 || !reflect.DeepEqual(runs, wantRuns) {
				t.Fatalf("RunningRuns reads %d statements: %+v %v; want %+v", *statements, runs, err, wantRuns)
			}
			checkExecutionListReads(t, s, statements, fullTasks, wantEdges)
			checkExecutionSelectionReads(t, s, statements, tasks)
		})
	}
}

func executionRunningRunsFixture(t *testing.T, s *Store, refs []graph.TaskRef) []Run {
	t.Helper()
	ctx := t.Context()
	at := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	var want []Run
	for _, ref := range refs {
		for _, stage := range []string{"implement", "review", "check"} {
			run := Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 3, Stage: stage,
				StartedAt: at, Worktree: "tree", BaseCommit: "base", CandidateCommit: "candidate", MergedCommit: "merged"}
			id, err := s.StartRun(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "check" {
				if err := s.FinishRun(ctx, id, "succeeded", "", "finished", at.Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
				continue
			}
			run.ID, run.Status, run.Progress = id, "running", "active"
			if err := s.SetRunProgress(ctx, id, run.Progress); err != nil {
				t.Fatal(err)
			}
			want = append(want, run)
		}
	}
	if _, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	return want
}

func checkExecutionSelectionReads(t *testing.T, s *Store, statements *int, tasks []graph.Task) {
	*statements = 0
	selections, err := s.TaskSelections(t.Context())
	if err != nil || *statements != 1 {
		t.Fatalf("TaskSelections reads %d statements for %d Tasks: %v", *statements, len(tasks), err)
	}
	for _, task := range tasks {
		state, ok := selections[[2]string{task.GoalID, task.ID}]
		one := executionState(t, s, task.GoalID, task.ID)
		one.GoalReviewRunID = 0
		if !ok || state != one {
			t.Fatalf("%s/%s selection: %+v, present=%t; want %+v", task.GoalID, task.ID, state, ok, one)
		}
	}
}

func checkExecutionConsoleReads(t *testing.T, s *Store, statements *int, tasks []graph.Task, edges []graph.Edge) {
	*statements = 0
	console, err := s.ConsoleTasks(t.Context(), "")
	if err != nil || *statements != 1 || len(console) != len(tasks) {
		t.Fatalf("ConsoleTasks reads %d statements, %d tasks: %v", *statements, len(console), err)
	}
	for i, row := range console {
		if !reflect.DeepEqual(row.Task, tasks[i]) || row.UpdatedAt == "" {
			t.Fatalf("console task %+v differs from graph task %+v", row, tasks[i])
		}
	}
	*statements = 0
	consoleEdges, err := s.ConsoleEdges(t.Context(), "")
	if err != nil || *statements != 1 || !reflect.DeepEqual(consoleEdges, edges) {
		t.Fatalf("ConsoleEdges reads %d statements, %d edges: %v", *statements, len(consoleEdges), err)
	}
}

func listTask(task graph.Task) graph.Task {
	task.Spec, task.Brief, task.ChecksRaw = "", "", "[]"
	task.Allowed, task.Checks = nil, nil
	return task
}

func checkExecutionListReads(t *testing.T, s *Store, statements *int, full []graph.Task, edges []graph.Edge) {
	ctx := t.Context()
	*statements = 0
	links, err := s.GraphEdges(ctx)
	if err != nil || *statements != 1 || !reflect.DeepEqual(links, edges) {
		t.Fatalf("GraphEdges statements=%d: %v, %+v", *statements, err, links)
	}
	*statements = 0
	priorities, err := s.GoalPriorities(ctx)
	if err != nil || *statements != 1 || !reflect.DeepEqual(priorities, map[string]int{"G-1": 1}) {
		t.Fatalf("GoalPriorities statements=%d: %v, %+v", *statements, err, priorities)
	}
	checkExecutionTaskListReads(t, s, statements, full)
	checkExecutionSpecReads(t, s, statements)
}

func checkExecutionTaskListReads(t *testing.T, s *Store, statements *int, full []graph.Task) {
	ctx := t.Context()
	var want, unfinished []graph.Task
	for _, task := range full {
		if task.GoalID == "G-1" {
			want = append(want, listTask(task))
		}
		if task.Status != graph.Done && !(task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ")) {
			row := listTask(task)
			row.Allowed = task.Allowed
			unfinished = append(unfinished, row)
		}
	}
	*statements = 0
	tasks, err := s.GoalTasks(ctx, []string{"G-1", DesignGoal, "unknown"})
	if err != nil || *statements != 1 || !reflect.DeepEqual(tasks, want) {
		t.Fatalf("GoalTasks statements=%d: %v, %+v", *statements, err, tasks)
	}
	*statements = 0
	tasks, err = s.UnfinishedTasks(ctx)
	if err != nil || *statements != 1 || !reflect.DeepEqual(tasks, unfinished) {
		t.Fatalf("UnfinishedTasks statements=%d: %v, %+v", *statements, err, tasks)
	}
}

func checkExecutionSpecReads(t *testing.T, s *Store, statements *int) {
	ctx := t.Context()
	*statements = 0
	specs, err := s.TaskSpecs(ctx, []graph.TaskRef{{GoalID: "G-1", ID: "T-1"}, {GoalID: DesignGoal, ID: DesignTask}, {GoalID: "missing", ID: "T-1"}})
	if err != nil || *statements != 1 || !reflect.DeepEqual(specs, map[string]string{"G-1/T-1": "G-1/T-1"}) {
		t.Fatalf("TaskSpecs statements=%d: %v, %+v", *statements, err, specs)
	}
	*statements = 0
	specs, err = s.TaskSpecs(ctx, nil)
	if err != nil || *statements != 1 || len(specs) != 0 {
		t.Fatalf("empty TaskSpecs statements=%d: %v, %+v", *statements, err, specs)
	}
}

// The per-Goal reads the wake replaced: concatenating them is the batch read's expected value.
func concatenatedGraph(t *testing.T, s *Store) ([]graph.Task, []graph.Edge) {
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
		links, err := s.Edges(ctx, goal.ID)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, part...)
		for _, edge := range links {
			if edge.GoalID == goal.ID {
				edges = append(edges, edge)
			}
		}
	}
	slices.SortFunc(edges, func(a, b graph.Edge) int {
		return cmp.Or(cmp.Compare(a.GoalID, b.GoalID), cmp.Compare(a.FromGoal, b.FromGoal), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return tasks, edges
}
