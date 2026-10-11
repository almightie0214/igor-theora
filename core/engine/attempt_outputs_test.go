package engine

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptOutputsRemoved(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{"merged", "failed", "blocked"} {
		t.Run(ending, func(t *testing.T) {
			t.Parallel()
			checkOutputEnding(t, ending)
		})
	}
	t.Run("restart continues", func(t *testing.T) {
		t.Parallel()
		checkOutputRestart(t, false)
	})
	t.Run("reset discards", func(t *testing.T) {
		t.Parallel()
		checkOutputRestart(t, true)
	})
}

func checkOutputEnding(t *testing.T, ending string) {
	f := newFixture(t, oneTask(), nil)
	f.deps.RunAllow = [][]string{childArgs("pass")}
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	dir := filepath.Join(f.dir, ".theora", "outputs", "g1--t1--a1")
	// Prepare must discard stale output even if no prior run owns it.
	f.write(filepath.Join(".theora", "outputs", "g1--t1--a1", "stale.txt"), "old output")
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			assertOutputAbsent(t, filepath.Join(dir, "stale.txt"))
			return response(toolCall("run", map[string]any{"argv": childArgs("pass")})), nil
		}
		data, err := os.ReadFile(filepath.Join(dir, "run.txt"))
		if err != nil || string(data) != "gate passed\n" {
			t.Errorf("active attempt output=%q err=%v", data, err)
			return codex.Response{}, fmt.Errorf("missing active output")
		}
		switch ending {
		case "failed":
			return codex.Response{}, &agent.RunError{Failure: string(graph.NoSubmit)}
		case "blocked":
			return response(toolCall("ask_user", map[string]any{"question": "Need a decision"})), nil
		default:
			return writeSubmit("t1.txt", "implemented\n"), nil
		}
	})
	status := graph.Done
	if ending == "failed" {
		status = graph.Blocked
	} else if ending == "blocked" {
		status = graph.Blocked
	}
	f.until(func() bool { return f.task("t1").Status == status })
	if ending == "merged" {
		assertOutputAbsent(t, dir)
		return
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("failure removed outputs: %v", err)
	}
}

func checkOutputRestart(t *testing.T, discard bool) {
	f := newFixture(t, oneTask(), nil)
	f.deps.RunAllow = [][]string{childArgs("pass")}
	f.e = New(f.deps)
	paused := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("run", map[string]any{"argv": childArgs("pass")})), nil
		}
		close(paused)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, paused)
	first := runsAt(f.runs("t1"), "implement")[0]
	dir := filepath.Join(f.dir, ".theora", "outputs", "g1--t1--a1")
	f.cancel()
	f.waitJobs()
	if data, err := os.ReadFile(filepath.Join(dir, "run.txt")); err != nil || string(data) != "gate passed\n" {
		t.Fatalf("interruption lost output: %q %v", data, err)
	}
	if discard {
		if err := os.RemoveAll(first.Worktree); err != nil {
			t.Fatal(err)
		}
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if discard {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("reset removed outputs: %v", err)
		}
		if f.task("t1").Status != graph.ReadyStatus {
			t.Fatal("missing worktree did not reset attempt")
		}
		return
	}
	a := f.e.continued[taskKey{"g1", "t1"}]
	if a == nil {
		t.Fatal("restart did not continue attempt")
	}
	for _, role := range []string{"implementer", "reviewer", "maestro"} {
		s := f.e.agentSpec(f.ctx, a, role)
		if s.OutputDir != dir {
			t.Fatalf("%s OutputDir=%q want=%q", role, s.OutputDir, dir)
		}
	}
	s := f.e.agentSpec(f.ctx, a, "reviewer")
	if data, err := os.ReadFile(filepath.Join(s.OutputDir, "run.txt")); err != nil || string(data) != "gate passed\n" {
		t.Fatalf("startup lost output: %q %v", data, err)
	}
	parent := &attemptState{task: a.task, worktree: filepath.Join(f.dir, ".theora", "worktrees", "maestro")}
	if f.e.agentSpec(f.ctx, parent, "maestro").OutputDir != "" {
		t.Fatal("Maestro without attempt worktree has output directory")
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "continued\n"), nil
	})
	f.done()
	assertOutputAbsent(t, dir)
}

func TestAttemptOutputsRemovedAfterMergeCloseError(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.RunAllow = [][]string{childArgs("pass")}
	f.e = New(f.deps)
	// Use the real store with a failing SQL update, not an alternate store API.
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TRIGGER merge_close_error BEFORE UPDATE ON runs
		WHEN OLD.stage = 'merge' AND NEW.status = 'succeeded'
		BEGIN SELECT RAISE(FAIL, 'merge run close unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("run", map[string]any{"argv": childArgs("pass")}),
			toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implemented\n"}),
			toolCall("submit", map[string]any{"summary": "Implement task", "tests_run": []string{"fixture gate"}})), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "outputs", "g1--t1--a1", "run.txt"))
		if err != nil || string(data) != "gate passed\n" {
			t.Errorf("missing full output before merge: %q %v", data, err)
			return codex.Response{}, fmt.Errorf("missing full output before merge")
		}
		return passReview(), nil
	})
	f.tick()
	f.waitJobs()
	if err := f.e.Tick(f.ctx); err == nil || !strings.Contains(err.Error(), "merge run close unavailable") {
		t.Fatalf("merge close error was not returned: %v", err)
	}
	task := f.task("t1")
	if task.Status != graph.Done || task.MergedCommit == f.base || task.MergedCommit != f.gitCmd("rev-parse", "refs/heads/goal/g1") {
		t.Fatalf("confirmed merge not collected: %+v", task)
	}
	merge := runsAt(f.runs("t1"), "merge")
	if len(merge) != 1 || merge[0].Status != "running" {
		t.Fatalf("did not exercise failed merge run close: %+v", merge)
	}
	assertOutputAbsent(t, filepath.Join(f.dir, ".theora", "outputs", "g1--t1--a1"))
}

func assertOutputAbsent(t *testing.T, path string) {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("output remains at %s: %v", path, err)
	}
}
