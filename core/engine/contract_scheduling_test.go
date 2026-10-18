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
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
	f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
	f.done()
	runs := runsAt(f.runs("t2"), "implement")
	if runs[0].BaseCommit != f.task("t1").MergedCommit {
		t.Fatalf("dependent base %s != prerequisite merge %s", runs[0].BaseCommit, f.task("t1").MergedCommit)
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
