package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EDirtyPrimaryCheckoutWaits(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("base.txt", "operator changes\n")
	f.until(func() bool { return clockWaitCount(f.clock) >= 1 })
	mergeRuns := runsAt(f.runs("t1"), "merge")
	if len(mergeRuns) != 1 || mergeRuns[0].Status != "running" {
		t.Fatalf("dirty checkout merge runs: %+v", mergeRuns)
	}
	f.clock.advance(30 * time.Second)
	f.until(func() bool { return clockWaitCount(f.clock) >= 2 })
	if head := f.gitCmd("rev-parse", "main"); head != f.base {
		t.Fatalf("dirty checkout advanced from %s to %s", f.base, head)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatalf("dirty wait consumed attempt: %+v", task)
	}
	if count := strings.Count(f.log.String(), `"level":"WARN"`); count != 1 {
		t.Fatalf("dirty wait logged %d warnings: %s", count, f.log.String())
	}
	assertOneDirtyNote(t, f, mergeRuns[0].ID)
	f.write("base.txt", "base\n")
	f.clock.advance(30 * time.Second)
	f.done()
	if task := f.task("t1"); task.Attempt != 1 || f.gitCmd("rev-parse", "main") != task.MergedCommit {
		t.Fatalf("clean checkout did not integrate original attempt: %+v", task)
	}
	if count := len(runsAt(f.runs("t1"), "merge")); count != 1 {
		t.Fatalf("dirty polling opened %d merge runs", count)
	}
	if data, err := os.ReadFile(filepath.Join(f.dir, "t1.txt")); err != nil || string(data) != "implemented\n" {
		t.Fatalf("primary checkout was not fast-forwarded: %q, %v", data, err)
	}
}

func assertOneDirtyNote(t *testing.T, f *fixture, runID int64) {
	events, err := f.db.Events(f.ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	notes := 0
	for _, event := range events {
		if event.Kind == "note" {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("dirty wait recorded %d note events: %+v", notes, events)
	}
}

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
	f.done()
	if _, err := os.Stat(lastTree); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry left last failed tree: %v", err)
	}
	runs := runsAt(f.runs("t1"), "prepare")
	if len(runs) != 3 || runs[0].Attempt != 1 || runs[1].Attempt != 2 || runs[2].Attempt != 1 {
		t.Fatalf("retry did not restart from attempt 1: %+v", runs)
	}
}
