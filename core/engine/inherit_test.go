package engine

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestAttemptFailureKeepsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		dir := f.e.attemptOutputs(f.task("t1"), 1)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "run.txt"), []byte("kept\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	task := f.task("t1")
	path, branch := f.e.taskTree(task, 1)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed attempt removed worktree: %v", err)
	}
	if data, err := os.ReadFile(path + ".owner"); err != nil || string(data) != branch {
		t.Fatalf("owner = %q, %v", data, err)
	}
	if _, err := os.Stat(f.e.attemptOutputs(task, 1)); err != nil {
		t.Fatalf("failed attempt removed outputs: %v", err)
	}
	if err := exec.Command("git", "-C", f.dir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run(); err != nil {
		t.Fatalf("failed attempt removed branch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch")); err != nil {
		t.Fatalf("salvage missing: %v", err)
	}
}

func TestE2ENextAttemptInheritsTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "kept\n"), nil
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2", "t1.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("inherited file = %q, %v", data, err)
		}
		requireText(t, req.Items[0].Text, "# Previous attempt", "Inherited worktree:", "Failure: gate_failed")
		if strings.Contains(req.Items[0].Text, "Salvage patch") || strings.Contains(req.Items[0].Text, "+kept") {
			t.Error("inherited packet included salvage body")
		}
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if f.task("t1").Attempt != 2 {
		t.Fatalf("next attempt did not run: %+v", f.task("t1"))
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1")); !os.IsNotExist(err) {
		t.Fatalf("old attempt path remained after move: %v", err)
	}
	assertUnchangedHead(t, f)
}

func assertUnchangedHead(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "capture") {
		if run.Attempt == 2 && strings.Contains(run.Result, `"unchanged":true`) && strings.Contains(run.Result, `"candidate_commit":"`) {
			return
		}
	}
	t.Fatal("unchanged inherited head was not the candidate")
}

func TestInheritMergesMovedHead(t *testing.T) {
	t.Parallel()
	t.Run("merge", checkInheritMerge)
	t.Run("conflict", checkInheritConflict)
}

func checkInheritMerge(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	moved := ""
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("other.txt", "moved\n")
			f.gitCmd("add", "other.txt")
			f.gitCmd("commit", "-qm", "move integration head")
			moved = strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
			return writeSubmit("t1.txt", "kept\n"), nil
		}
		requireText(t, req.Items[0].Text, "base_commit: "+moved, "Inherited worktree:")
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2", "other.txt"))
		if err != nil || string(data) != "moved\n" {
			t.Errorf("merged file = %q, %v", data, err)
		}
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") >= 2 })
	prepares := runsAt(f.runs("t1"), "prepare")
	if len(prepares) < 2 || !strings.Contains(prepares[1].Result, `"base_commit":"`+moved+`"`) {
		t.Fatalf("prepare base = %s, want %s", prepares[1].Result, moved)
	}
}

func checkInheritConflict(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("t1.txt", "main side\n")
			f.gitCmd("add", "t1.txt")
			f.gitCmd("commit", "-qm", "conflict on integration")
			return writeSubmit("t1.txt", "task side\n"), nil
		}
		if strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("conflict was inherited")
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a2", "t1.txt"))
		if err != nil || string(data) == "task side\n" {
			t.Errorf("fresh tree kept the conflicting side: %q %v", data, err)
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") >= 2 })
	requireText(t, f.log.String(), "inherit skipped", "merge conflict")
}

func TestInheritContinuesConversation(t *testing.T) {
	t.Parallel()
	t.Run("limit", checkInheritTalk)
	t.Run("context", checkInheritContextFresh)
}

func checkInheritTalk(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxTotalTokens = 20
	f.setGate(childArgs("fail-merged"))
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.gitCmd("commit", "--allow-empty", "-qm", "move head before merged gate")
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			resp := writeSubmit("t1.txt", "kept\n")
			resp.Usage = codex.Usage{Output: 15}
			return resp, nil
		}
		text := requestText(req)
		requireText(t, text, "# Goal", "# Attempt 2", "merged_gate_failed")
		if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Attempt 2\n") {
			t.Errorf("attempt notice is not the latest user message: %q", req.Items[len(req.Items)-1].Text)
		}
		if strings.Contains(text, "Salvage patch") {
			t.Error("continued conversation included salvage body")
		}
		resp := writeSubmit("t1.txt", "kept\n")
		resp.Usage = codex.Usage{Output: 15}
		return resp, nil
	})
	f.until(func() bool {
		return f.provider.count("t1/implementer") >= 2 && f.task("t1").Status != graph.Running
	})
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) < 2 || runs[1].Failure == graph.BudgetExhausted {
		t.Fatalf("new attempt did not get a fresh budget: %+v", runs)
	}
	var result struct {
		Inherited struct {
			Conversation int64 `json:"conversation"`
		} `json:"inherited"`
	}
	prepares := runsAt(f.runs("t1"), "prepare")
	if err := json.Unmarshal([]byte(prepares[1].Result), &result); err != nil || result.Inherited.Conversation == 0 {
		t.Fatalf("prepare did not record continued conversation: %s %v", prepares[1].Result, err)
	}
}

func checkInheritContextFresh(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			path, _ := f.e.taskTree(f.task("t1"), 1)
			if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("kept\n"), 0600); err != nil {
				t.Fatal(err)
			}
			return codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "too large"}, nil
		}
		if strings.Contains(requestText(req), "# Attempt ") {
			t.Error("context overflow continued the conversation")
		}
		requireText(t, req.Items[0].Text, "Inherited worktree:")
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.until(func() bool { return f.provider.count("t1/implementer") >= 2 })
}

func TestInheritRejectsMismatchedHead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	path, _ := f.e.taskTree(f.task("t1"), 1)
	if out, err := exec.Command("git", "-C", path, "reset", "--hard", "HEAD~1").CombinedOutput(); err != nil {
		t.Fatalf("reset worktree: %v\n%s", err, out)
	}
	f.setGate(childArgs("pass"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("mismatched head was inherited")
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	requireText(t, f.log.String(), "inherit skipped", "recorded commit is not an ancestor of HEAD")
	if f.gitCmd("show", "main:t1.txt") != "fresh" {
		t.Fatal("fallback did not create a new candidate")
	}
}

func TestRetryInheritsBlockedTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "blocked\n"), nil
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "t1.txt"))
		if err != nil || string(data) != "blocked\n" {
			t.Errorf("retry lost blocked tree: %q %v", data, err)
		}
		requireText(t, req.Items[0].Text, "Inherited worktree:", "Failure: gate_failed")
		return writeSubmit("t1.txt", "blocked\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	f.setGate(childArgs("pass"))
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatalf("retry did not finish attempt 1: %+v", f.task("t1"))
	}
}

func TestResetKeepsTreeForPrepare(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	started := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			if err := os.WriteFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "kept.txt"), []byte("kept\n"), 0600); err != nil {
				t.Error(err)
			}
			close(started)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "worktrees", "g1--t1--a1", "kept.txt"))
		if err != nil || string(data) != "kept\n" {
			t.Errorf("reset dropped kept file: %q %v", data, err)
		}
		if strings.Contains(req.Items[0].Text, "Salvage patch") {
			t.Error("inherited reset packet included salvage body")
		}
		return writeSubmit("kept.txt", "kept\n"), nil
	})
	f.tick()
	awaitSignal(t, started)
	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(context.Background())
	run := runsAt(f.runs("t1"), "implement")[0]
	if err := f.db.AppendEvent(f.ctx, run.ID, "note", "{", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	path, _ := f.e.taskTree(f.task("t1"), 1)
	if _, err := os.Stat(filepath.Join(path, "kept.txt")); err != nil {
		t.Fatalf("reset removed worktree: %v", err)
	}
	if f.task("t1").Status != graph.ReadyStatus {
		t.Fatalf("reset did not return the task to ready: %+v", f.task("t1"))
	}
	f.done()
}

func TestInheritFindsPreviousTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	task := f.task("t1")
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	older, olderBranch := f.e.taskTree(task, 1)
	newer, newerBranch := f.e.taskTree(task, 2)
	if err := f.git.AddWorktree(f.ctx, older, olderBranch, base); err != nil {
		t.Fatal(err)
	}
	if err := f.git.AddWorktree(f.ctx, newer, newerBranch, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newer, "kept.txt"), []byte("newer\n"), 0600); err != nil {
		t.Fatal(err)
	}
	seedOwnedRun(t, f, 1, older, base)
	seedOwnedRun(t, f, 2, newer, base)
	task.Attempt = 3
	path, branch := f.e.taskTree(task, 3)
	id := openPrepare(t, f, task, path, base)
	a := &attemptState{task: task, worktree: path, branch: branch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !adopted {
		t.Fatalf("adopt = %v, %v", adopted, err)
	}
	if _, err := os.Stat(filepath.Join(path, "kept.txt")); err != nil {
		t.Fatalf("newest tree was not moved: %v", err)
	}
	if _, err := os.Stat(older); !os.IsNotExist(err) {
		t.Fatalf("older tree remained: %v", err)
	}
	if _, err := os.Stat(newer); !os.IsNotExist(err) {
		t.Fatalf("source path remained: %v", err)
	}
}

func TestInheritMoveCompletesAfterInterrupt(t *testing.T) {
	t.Parallel()
	f, task, base, toPath, toBranch, p := seedInterruptedMove(t)
	r := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: r, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !adopted {
		t.Fatalf("R did not finish the move: %v, %v", adopted, err)
	}
	if data, err := os.ReadFile(filepath.Join(toPath, "kept.txt")); err != nil || string(data) != "moved\n" {
		t.Fatalf("moved file = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(f.e.attemptOutputs(task, 2), "run.txt")); err != nil || string(data) != "out\n" {
		t.Fatalf("outputs were not moved: %q %v", data, err)
	}
	if !journalClosed(t, f, r, p, "inherited") {
		t.Fatal("R did not close P's journal")
	}
	again := openPrepare(t, f, task, toPath, base)
	b := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: again, base: base}
	if adopted, err = f.e.adoptTree(f.ctx, b); err != nil || !adopted {
		t.Fatalf("closed journal was selected again: %v, %v", adopted, err)
	}
	if !journalClosed(t, f, again, p, "inherited") && strings.Contains(f.log.String(), "cannot judge") {
		t.Fatal("closed journal was reopened")
	}
}

func seedInterruptedMove(t *testing.T) (*fixture, graph.Task, string, string, string, int64) {
	f := newFixture(t, oneTask(), nil)
	task := f.task("t1")
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	fromPath, fromBranch := f.e.taskTree(task, 1)
	if err := f.git.AddWorktree(f.ctx, fromPath, fromBranch, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fromPath, "kept.txt"), []byte("moved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.e.attemptOutputs(task, 1), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.e.attemptOutputs(task, 1), "run.txt"), []byte("out\n"), 0600); err != nil {
		t.Fatal(err)
	}
	task.Attempt = 2
	toPath, toBranch := f.e.taskTree(task, 2)
	if out, err := exec.Command("git", "-C", f.dir, "branch", "-m", fromBranch, toBranch).CombinedOutput(); err != nil {
		t.Fatalf("partial rename: %v\n%s", err, out)
	}
	p := openPrepare(t, f, task, fromPath, base)
	writeJournal(t, f, p, fromBranch, toBranch, base)
	if err := f.db.FinishRun(f.ctx, p, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	q := openPrepare(t, f, task, fromPath, base)
	if err := f.db.FinishRun(f.ctx, q, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return f, task, base, toPath, toBranch, p
}
