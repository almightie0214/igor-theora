package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func clockWaitCount(clock *testClock) int {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.waits
}

func TestE2ERestartFallsBackToReset(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	started := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return writeSubmit("t1.txt", "after restart\n"), nil
		}
		close(started)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, started)
	first := runsAt(f.runs("t1"), "implement")[0]
	f.cancel()
	f.waitJobs()
	if err := os.RemoveAll(first.Worktree); err != nil {
		t.Fatal(err)
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 1 {
		t.Fatalf("restart reset changed attempt: %+v", task)
	}
	if _, err := os.Stat(first.Worktree); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old task tree remains: %v", err)
	}
	run := runsAt(f.runs("t1"), "implement")[0]
	if run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatalf("old run not interrupted: %+v", run)
	}
	f.done()
	for _, stage := range []string{"prepare", "implement"} {
		runs := runsAt(f.runs("t1"), stage)
		if len(runs) != 2 || runs[0].ID == runs[1].ID || runs[0].Attempt != 1 || runs[1].Attempt != 1 {
			t.Errorf("restart must create distinct %s runs in attempt 1: %+v", stage, runs)
		}
	}
}

func TestE2EInterruptKillsChildren(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	path := filepath.Join(f.dir, ".theora", "heartbeat")
	f.setGate(childArgs("tree", path))
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	f.until(func() bool { info, err := os.Stat(path); return err == nil && info.Size() > 0 })
	f.cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupt returned %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("engine did not stop child processes within 30 seconds")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	<-time.After(150 * time.Millisecond)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("descendant still writing after shutdown: %d -> %d", len(before), len(after))
	}
	runs := runsAt(f.runs("t1"), "gate")
	if len(runs) != 1 || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatalf("interrupted gate not closed: %+v", runs)
	}
}

func TestE2EAttemptsExhaustedBlocksAndRetryUnblocks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Attempt != 2 || task.BlockedReason != string(graph.GateFailed) {
		t.Fatalf("attempt exhaustion result: %+v", task)
	}
	lastTree := filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2")
	if _, err := os.Stat(lastTree); err != nil {
		t.Fatalf("last failed tree was removed: %v", err)
	}
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 0 {
		t.Fatalf("retry did not reset counter: %+v", task)
	}
	f.setGate(childArgs("pass"))
	f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
	f.done()
	if _, err := os.Stat(lastTree); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry left last failed tree: %v", err)
	}
	runs := runsAt(f.runs("t1"), "prepare")
	if len(runs) != 3 || runs[0].Attempt != 1 || runs[1].Attempt != 2 || runs[2].Attempt != 1 {
		t.Fatalf("retry did not restart from attempt 1: %+v", runs)
	}
}
