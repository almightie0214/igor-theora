package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/graph"
	"os"

	"strings"
	"testing"
)

func caseHappyPathSingleTask(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.done()
	task := f.task("t1")
	if task.Attempt != 1 || task.MergedCommit == f.base || f.remoteHead() != task.MergedCommit {
		t.Fatalf("unexpected result %+v", task)
	}
	runs := f.runs("t1")
	if len(runs) != 6 {
		t.Fatalf("want six stages, got %+v", runs)
	}
	events := 0
	for i, stage := range []string{"prepare", "implement", "capture", "gate", "review", "merge"} {
		if runs[i].Stage != stage || runs[i].Status != "succeeded" {
			t.Errorf("run %d: %+v", i, runs[i])
		}
		rows, err := f.db.Events(f.ctx, runs[i].ID)
		if err != nil {
			t.Fatal(err)
		}
		events += len(rows)
	}
	if events == 0 {
		t.Error("no recorded events")
	}
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Errorf("task worktree remains: %v", err)
	}
}

func caseDependencyOrder(t *testing.T) {
	t.Parallel()
	t.Run("execution ordering", testSchedulingOrder)
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
	f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
	f.done()
	runs := runsAt(f.runs("t2"), "implement")
	if runs[0].BaseCommit != f.task("t1").MergedCommit {
		t.Fatalf("dependent base %s != prerequisite merge %s", runs[0].BaseCommit, f.task("t1").MergedCommit)
	}
}

func testSchedulingOrder(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name       string
		priorities []string
		deselect   bool
		change     bool
		want       []string
	}{
		{name: "longest chain before earliest request", want: []string{"long"}},
		{name: "priority and cross goal prerequisite", priorities: []string{"high"}, want: []string{"prep", "target"}},
		{name: "smaller rank first", priorities: []string{"high", "long"}, want: []string{"prep"}},
		{name: "priority does not select", priorities: []string{"high"}, deselect: true, want: []string{"long"}},
		{name: "list change at next admission", change: true, want: []string{"long", "prep", "target"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			f := schedulingFixture(t)
			if row.deselect {
				selectExecution(t, f, "goal", "stop", "high")
				selectExecution(t, f, "goal", "stop", "before")
			}
			setSchedulingPriority(t, f, row.priorities)
			for i, id := range row.want {
				entered, release := holdControlTask(f, id)
				f.tick()
				if len(f.e.active) != 1 {
					t.Fatalf("expected one dispatch, got %d", len(f.e.active))
				}
				var j *job
				for key, active := range f.e.active {
					if key.task != id {
						t.Fatalf("started %s/%s; want %s", key.goal, key.task, id)
					}
					j = active
				}
				awaitSignal(t, f.waitCtx, entered)
				if i == 0 && row.change {
					setSchedulingPriority(t, f, []string{"high"})
					f.tick()
					if f.e.active[taskKey{j.task.GoalID, id}] != j {
						t.Fatal("priority change interrupted active work")
					}
				}
				release <- struct{}{}
				awaitAttempt(f, j)
				if err := f.e.collect(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func schedulingFixture(t *testing.T) *fixture {
	f := newFixture(t, controlTasks("short"), nil)
	addExecutionGoal(t, f, "long", controlTasks("long", "middle", "end"), []graph.Edge{{From: "long", To: "middle"}, {From: "middle", To: "end"}})
	addExecutionGoal(t, f, "before", controlTasks("prep"), nil)
	addExecutionGoal(t, f, "high", controlTasks("target"), []graph.Edge{{FromGoal: "before", From: "prep", To: "target"}})
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.e.deps.Limits.MaxParallelTasks = 1
	return f
}

func setSchedulingPriority(t *testing.T, f *fixture, goals []string) {
	c, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SetGoalPriority(f.ctx, goals, c.Generation); err != nil {
		t.Fatal(err)
	}
}

func caseTouchesPreventConcurrentStart(t *testing.T) {
	t.Parallel()
	for _, touches := range [][]string{{"SRC/"}, nil} {
		t.Run(strings.Join(touches, ""), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: touches}, {ID: "t2", Touches: []string{"src/file.txt"}}}, nil)
			entered := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				return writeSubmit("t1.txt", "first\n"), nil
			})
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			f.tick()
			if f.task("t2").Status == graph.Running || len(f.runs("t2")) != 0 {
				t.Fatal("overlapping or unspecified touches started concurrently")
			}
			release <- struct{}{}
			f.done()
		})
	}
}
