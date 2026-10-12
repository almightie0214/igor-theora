package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EHappyPathSingleTask(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.done()
	task := f.task("t1")
	if task.Attempt != 1 || task.MergedCommit == f.base || f.gitCmd("rev-parse", "refs/remotes/fixture/main") != task.MergedCommit {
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
func TestE2EDependencyOrder(t *testing.T) {
	t.Parallel()
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}
	f := newFixture(t, tasks, []graph.Edge{{From: "t1", To: "t2"}})
	f.done()
	runs := runsAt(f.runs("t2"), "implement")
	if runs[0].BaseCommit != f.task("t1").MergedCommit {
		t.Fatalf("dependent base %s != prerequisite merge %s", runs[0].BaseCommit, f.task("t1").MergedCommit)
	}
}

// Block both candidate gates so capture sync cannot consume the first merge
// before the other Task reaches its own merge stage.
type pairedGate struct {
	entered chan struct{}
	release chan struct{}
}

func (g pairedGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) != "integration" {
		g.entered <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
			return gate.Report{}, ctx.Err()
		}
	}
	return CommandGate{}.Run(ctx, path, commands, opts)
}

func TestE2EParallelTasksSerializedMerge(t *testing.T) {
	// Sequential: Both Tasks share a Goal and barriers to verify the second merge's nested gate.
	t.Parallel()
	f := newGitFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	marker := filepath.Join(f.dir, ".theora", "merged-gate-started")
	proceed := filepath.Join(f.dir, ".theora", "merged-gate-release")
	f.setGate(childArgs("merged", marker, proceed))
	gatesReady := pairedGate{make(chan struct{}, 2), make(chan struct{})}
	f.e.deps.Gate = gatesReady
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)
	for _, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return writeSubmit(packetValue(req.Items[0].Text, "ID: ")+".txt", "parallel\n"), nil
		})
	}
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, entered)
	if f.task("t1").Status != graph.Running || f.task("t2").Status != graph.Running {
		t.Fatal("tasks did not run together")
	}
	release <- struct{}{}
	release <- struct{}{}
	awaitSignal(t, gatesReady.entered)
	awaitSignal(t, gatesReady.entered)
	for _, id := range []string{"t1", "t2"} {
		capture := runsAt(f.runs(id), "capture")[0]
		if capture.BaseCommit != f.base || readCaptureSync(syncEvents(t, f, capture.ID)) != nil {
			t.Fatal("candidate did not reach gate on the original Goal base")
		}
	}
	close(gatesReady.release)
	f.until(func() bool { _, err := os.Stat(marker); return err == nil })
	second := ""
	for _, id := range []string{"t1", "t2"} {
		if len(runsAt(f.runs(id), "gate")) == 2 {
			second = id
		}
	}
	if second == "" {
		t.Fatal("no merged-tree gate")
	}
	assertOpenMergedGate(t, f, second)
	f.write(".theora/merged-gate-release", "continue")
	f.done()
	runs := f.runs(second)
	gates := runsAt(runs, "gate")
	merge := runsAt(runs, "merge")[0]
	last := gates[1]
	if last.ID <= merge.ID || last.Worktree != filepath.Join(f.dir, ".theora", "worktrees", "integration") || last.FinishedAt.After(merge.FinishedAt) || last.StartedAt.Before(merge.StartedAt) {
		t.Fatalf("merged gate not nested: %+v / %+v", last, merge)
	}
	if len(strings.Fields(f.gitCmd("show", "-s", "--format=%P", f.task(second).MergedCommit))) != 2 {
		t.Error("second integration is not a merge commit")
	}
}
func assertOpenMergedGate(t *testing.T, f *fixture, taskID string) {
	open, err := f.db.OpenRuns(f.ctx, graph.TaskRef{GoalID: "g1", ID: taskID})
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 2 || open[0].Stage != "merge" || open[1].Stage != "gate" {
		t.Fatalf("merged gate must run inside open merge: %+v", open)
	}
}
func TestE2ETouchesPreventConcurrentStart(t *testing.T) {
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
			awaitSignal(t, entered)
			f.tick()
			if f.task("t2").Status == graph.Running || len(f.runs("t2")) != 0 {
				t.Fatal("overlapping or unspecified touches started concurrently")
			}
			release <- struct{}{}
			f.done()
		})
	}
}
func TestE2EMaxParallelIsRespected(t *testing.T) {
	// Sequential: Tasks share admission slots and barriers so later admission depends on earlier completion.
	t.Parallel()
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}, {ID: "t3", Touches: []string{"t3"}}}
	f := newFixture(t, tasks, nil)
	entered := make(chan struct{}, 3)
	release := make(chan struct{})
	defer close(release)
	for _, task := range tasks {
		f.provider.set(task.ID+"/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n > 0 {
				return writeSubmit(packetValue(req.Items[0].Text, "ID: ")+".txt", "bounded\n"), nil
			}
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			if packetValue(req.Items[0].Text, "ID: ") == "t3" {
				// A retry must not wait on the first-start barrier again.
				return response(toolCall("submit", map[string]any{"summary": "Empty first attempt", "tests_run": []string{}})), nil
			}
			return writeSubmit(packetValue(req.Items[0].Text, "ID: ")+".txt", "bounded\n"), nil
		})
	}
	f.tick()
	awaitSignal(t, entered)
	awaitSignal(t, entered)
	f.tick()
	running, err := f.db.RunningTasks(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(running) != 2 || f.provider.count("t3/implementer") != 0 {
		t.Fatalf("parallel limit violated: %+v", running)
	}
	release <- struct{}{}
	release <- struct{}{}
	f.until(func() bool { return f.provider.count("t3/implementer") == 1 })
	release <- struct{}{}
	f.until(func() bool { return completedWithinSlots(t, f, 2) })
	if runsAt(f.runs("t3"), "capture")[0].Failure != graph.EmptyCandidate {
		t.Fatal("third task did not exercise retry admission")
	}
}

func completedWithinSlots(t *testing.T, f *fixture, limit int) bool {
	tasks, err := f.db.Tasks(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	running := 0
	for _, task := range tasks {
		if task.Status == graph.Running {
			running++
		}
	}
	if running > limit {
		t.Fatalf("running tasks %d exceed slot limit %d", running, limit)
	}
	return graph.GoalStatus(tasks) == "done"
}
