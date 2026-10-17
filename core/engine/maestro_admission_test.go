package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func blockForMaestro(f *fixture, id string) int64 {
	f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition(id, graph.Event{Kind: graph.AttemptStarted})
	task := f.task(id)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: id, Attempt: task.Attempt, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, run, "failed", graph.NeedsInput, `{"question":"Choose"}`, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
	f.transition(id, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Choose", MaxAttempts: f.deps.Limits.MaxAttempts})
	return run
}

func TestMaestroAdmissionBackoffAndAuth(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			blockForMaestro(f, "t1")
			f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					if kind == graph.ProviderUnavailable {
						return codex.Response{}, codex.ErrProviderUnavailable
					}
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Unauthorized"}
				}
				return response(toolCall("escalate", map[string]any{"reason": "Human choice", "to": "human"})), nil
			})
			f.until(func() bool {
				runs := runsAt(f.runs("t1"), "maestro")
				return len(runs) == 1 && runs[0].Status == "failed"
			})
			f.waitJobs()
			for i := 0; i < 3; i++ {
				f.tick()
			}
			if f.e.canStart() || f.provider.count("t1/maestro") != 1 {
				t.Fatal("provider pause ignored")
			}
			if kind == graph.ProviderUnavailable {
				f.clock.advance(f.deps.Limits.ProviderBackoffInitial)
			} else {
				f.write(filepath.Join(".theora", "config", "codex-auth.json"), "new auth")
			}
			f.until(func() bool {
				runs := runsAt(f.runs("t1"), "maestro")
				return len(runs) == 2 && runs[1].Status == "succeeded"
			})
			c := automaticMaestro(f.task("t1"), runsAt(f.runs("t1"), "maestro"))
			if c != nil || f.task("t1").Attempt != 1 {
				t.Fatalf("Task state changed: %+v", f.task("t1"))
			}
			if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "maestro")); err == nil {
				f.waitJobs()
			}
		})
	}
}

func TestMaestroOneAtATimeOutsideAttemptSlots(t *testing.T) {
	// Sequential: The two Maestro jobs share one slot while the independent Task uses an attempt slot.
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}, {ID: "t3", Touches: []string{"t3.txt"}}}, nil)
	blockForMaestro(f, "t2")
	f.clock.advance(time.Second)
	blockForMaestro(f, "t1")
	f.deps.Limits.MaxParallelTasks = 1
	f.e = New(f.deps)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	f.provider.set("t2/maestro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return response(toolCall("escalate", map[string]any{"reason": "Oldest", "to": "human"})), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("oldest Maestro did not start")
	}
	f.until(func() bool { return f.task("t3").Status == graph.Done })
	if f.provider.count("t1/maestro") != 0 {
		t.Fatal("second Maestro ran concurrently")
	}
	close(release)
	f.until(func() bool { return f.provider.count("t1/maestro") == 1 })
	f.waitJobs()
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if f.provider.count("t2/maestro") != 1 || f.provider.count("t1/maestro") != 1 {
		t.Fatal("succeeded escalation did not suppress automatic trigger")
	}
}

func TestMaestroReset(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
	if err := f.git.AddWorktree(f.ctx, path, "", f.base); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: 1, StartedAt: f.clock.Now(), Worktree: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].ID != id || runs[0].Status != "interrupted" {
		t.Fatalf("startup: %+v", runs)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale maestro checkout: %v", err)
	}
}

func TestMaestroShutdown(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1")
	path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
	entered := make(chan struct{}, 1)
	f.provider.set("t1/maestro", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("Maestro did not start")
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Round != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("shutdown: %+v", runs)
	}
	if f.task("t1").Status != graph.Blocked {
		t.Fatal("Maestro shutdown changed Task")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("shutdown left worktree: %v", err)
	}
}
