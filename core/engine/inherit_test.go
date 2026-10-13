package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestAttemptFailureKeepsTree(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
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
	if _, err := f.git.Local(f.ctx, f.dir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		t.Fatalf("failed attempt removed branch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch")); err != nil {
		t.Fatalf("salvage missing: %v", err)
	}
}

func TestE2ENextAttemptInheritsTree(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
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
	assertMoveJSON(t, f)
}

func assertMoveJSON(t *testing.T, f *fixture) {
	for _, run := range runsAt(f.runs("t1"), "prepare") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != "note" || !strings.Contains(event.Payload, `"inherit_move"`) || strings.Contains(event.Payload, "inherit_move_done") {
				continue
			}
			var wrapped struct {
				Move map[string]any `json:"inherit_move"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &wrapped); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"from", "to", "from_branch", "to_branch", "commit", "journal_run"} {
				if _, ok := wrapped.Move[key]; !ok {
					t.Fatalf("persisted move note missing %s: %s", key, event.Payload)
				}
			}
			return
		}
	}
	t.Fatal("inherit_move note missing")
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
	t.Run("conflict", TestInheritKeepsWorktreeOnConflict)
}

func checkInheritMerge(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	moved := ""
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("other.txt", "moved\n")
			f.gitCmd("add", "other.txt")
			f.gitCmd("commit", "-qm", "move integration head")
			f.moveMain("HEAD")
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

func TestInheritContinuesConversation(t *testing.T) {
	t.Parallel()
	t.Run("limit", func(t *testing.T) { t.Parallel(); checkInheritTalk(t) })
	t.Run("context", func(t *testing.T) { t.Parallel(); checkInheritContextFresh(t) })
}

func checkInheritTalk(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxTotalTokens = 20
	// Inheritance exercises the consuming merged-gate failure at the round cap.
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail-merged"))
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.emptyCommit()
			f.moveMain("HEAD")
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
	f := newGitFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.setGate(childArgs("fail"))
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	path, _ := f.e.taskTree(f.task("t1"), 1)
	if out, err := f.git.Local(f.ctx, path, "reset", "--hard", "HEAD~1"); err != nil {
		t.Fatalf("reset worktree: %v\n%s", err, out)
	}
	f.setGate(childArgs("pass"))
	f.moveMain("HEAD")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && strings.Contains(req.Items[0].Text, "Inherited worktree:") {
			t.Error("mismatched head was inherited")
		}
		return writeSubmit("t1.txt", "fresh\n"), nil
	})
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	requireText(t, f.log.String(), "inherit skipped", "recorded commit is not an ancestor of HEAD")
	if f.gitCmd("show", "refs/remotes/fixture/main:t1.txt") != "fresh" {
		t.Fatal("fallback did not create a new candidate")
	}
}

func TestRetryInheritsBlockedTree(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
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
	f.moveMain("HEAD")
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
		t.Fatalf("retry did not finish attempt 1: %+v", f.task("t1"))
	}
}

func TestResetKeepsTreeForPrepare(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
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
	// The usage trigger parses notes at INSERT; a request lets malformed JSON
	// reach Reset's event validation so this still tests retention of the tree.
	if err := f.db.AppendEvent(f.ctx, run.ID, "model_request", "{", f.clock.Now()); err != nil {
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
	f := newGitFixture(t, oneTask(), nil)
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
	t.Run("rename", checkMoveAfterRename)
	for _, cut := range []string{"note", "move", "owner", "outputs"} {
		t.Run(cut, func(t *testing.T) { t.Parallel(); finishCut(t, cut) })
	}
	t.Run("ambiguous", checkAmbiguousRename)
	t.Run("head", checkJournalHeadBehind)
	t.Run("registration", checkJournalOtherBranch)
}

func checkMoveAfterRename(t *testing.T) {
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
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	again := openPrepare(t, f, task, toPath, base)
	b := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: again, base: base}
	if adopted, err = f.e.adoptTree(f.ctx, b); err != nil || !adopted {
		t.Fatalf("closed journal was selected again: %v, %v", adopted, err)
	}
	if journalClosed(t, f, again, p, "inherited") {
		t.Fatal("closed journal was reopened")
	}
}

func seedInterruptedMove(t *testing.T) (*fixture, graph.Task, string, string, string, int64) {
	f := newGitFixture(t, oneTask(), nil)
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
	if out, err := f.git.Local(f.ctx, f.dir, "branch", "-m", fromBranch, toBranch); err != nil {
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

func finishCut(t *testing.T, cut string) {
	f, task, base, toPath, toBranch, p := seedPartialMove(t, cut)
	r := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: r, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !adopted {
		t.Fatalf("cut %s was not finished: %v, %v log=%s", cut, adopted, err, f.log.String())
	}
	if data, err := os.ReadFile(filepath.Join(toPath, "kept.txt")); err != nil || string(data) != "moved\n" {
		t.Fatalf("cut %s file = %q, %v", cut, data, err)
	}
	if !journalClosed(t, f, r, p, "inherited") {
		t.Fatalf("cut %s did not close the journal", cut)
	}
}

func seedPartialMove(t *testing.T, cut string) (*fixture, graph.Task, string, string, string, int64) {
	f := newGitFixture(t, oneTask(), nil)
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
	p := openPrepare(t, f, task, fromPath, base)
	writeJournal(t, f, p, fromBranch, toBranch, base)
	if err := f.db.FinishRun(f.ctx, p, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	applyCut(t, f, task, cut, fromPath, toPath, fromBranch, toBranch)
	q := openPrepare(t, f, task, fromPath, base)
	if err := f.db.FinishRun(f.ctx, q, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return f, task, base, toPath, toBranch, p
}

func applyCut(t *testing.T, f *fixture, task graph.Task, cut, fromPath, toPath, fromBranch, toBranch string) {
	if cut == "note" {
		return
	}
	if err := f.git.RenameBranch(f.ctx, fromBranch, toBranch); err != nil {
		t.Fatal(err)
	}
	if cut == "rename" {
		return
	}
	if err := f.git.MoveWorktree(f.ctx, fromPath, toPath); err != nil {
		t.Fatal(err)
	}
	if cut == "move" {
		return
	}
	if err := f.git.WriteOwner(toPath, toBranch); err != nil || f.git.RemoveOwner(fromPath) != nil {
		t.Fatal("owner step")
	}
	if cut == "owner" {
		return
	}
	if err := os.Rename(f.e.attemptOutputs(task, 1), f.e.attemptOutputs(task, 2)); err != nil {
		t.Fatal(err)
	}
	if cut != "outputs" {
		t.Fatalf("unknown cut %s", cut)
	}
}

func checkAmbiguousRename(t *testing.T) {
	t.Parallel()
	f, task, base, toPath, toBranch, p := seedPartialMove(t, "rename")
	fromPath, fromBranch := f.e.taskTree(task, 1)
	if out, err := f.git.Local(f.ctx, f.dir, "branch", fromBranch, toBranch); err != nil {
		t.Fatalf("recreate source branch: %v\n%s", err, out)
	}
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || adopted {
		t.Fatalf("ambiguous rename adopted=%v err=%v log=%s", adopted, err, f.log.String())
	}
	if _, err := os.Stat(fromPath); !os.IsNotExist(err) {
		t.Fatalf("ambiguous checkout remained: %v", err)
	}
	for _, branch := range []string{fromBranch, toBranch} {
		if _, err := f.git.Local(f.ctx, f.dir, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
			t.Fatalf("branch %s remained after abandon", branch)
		}
	}
	if !journalClosed(t, f, id, p, "abandoned") {
		t.Fatal("ambiguous journal was not abandoned")
	}
}

func checkJournalHeadBehind(t *testing.T) {
	t.Parallel()
	f, task, path, base, child := seedChildCommit(t)
	if out, err := f.git.Local(f.ctx, path, "reset", "--hard", base); err != nil {
		t.Fatalf("reset source: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(path, "notes.txt"), []byte("dirty\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, toPath := f.e.taskTree(task, 2)
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: taskBranch(f, task, 2), round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || adopted {
		t.Fatalf("journal behind HEAD adopted=%v err=%v log=%s", adopted, err, f.log.String())
	}
	requireText(t, f.log.String(), "recorded commit is not an ancestor of HEAD")
	if _, err := os.Stat(toPath); !os.IsNotExist(err) {
		t.Fatalf("rejected journal moved the path: %v", err)
	}
	if child == base {
		t.Fatal("child commit was not distinct")
	}
}

func checkJournalOtherBranch(t *testing.T) {
	t.Parallel()
	f, task, base, _, _, _ := seedPartialMove(t, "note")
	fromPath, _ := f.e.taskTree(task, 1)
	toPath, toBranch := f.e.taskTree(task, 2)
	if out, err := f.git.Local(f.ctx, fromPath, "checkout", "-b", "theora/other"); err != nil {
		t.Fatalf("switch branch: %v\n%s", err, out)
	}
	id := openPrepare(t, f, task, toPath, base)
	a := &attemptState{task: task, worktree: toPath, branch: toBranch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || adopted {
		t.Fatalf("foreign registration adopted=%v err=%v log=%s", adopted, err, f.log.String())
	}
	requireText(t, f.log.String(), "worktree registration does not match journal")
	if _, err := os.Stat(toPath); !os.IsNotExist(err) {
		t.Fatalf("foreign registration created the destination: %v", err)
	}
	if _, err := os.Stat(fromPath); err != nil {
		t.Fatalf("foreign checkout was removed: %v", err)
	}
}

func taskBranch(f *fixture, task graph.Task, attempt int) string {
	_, branch := f.e.taskTree(task, attempt)
	return branch
}

func seedChildCommit(t *testing.T) (*fixture, graph.Task, string, string, string) {
	f := newGitFixture(t, oneTask(), nil)
	task := f.task("t1")
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	path, branch := f.e.taskTree(task, 1)
	if err := f.git.AddWorktree(f.ctx, path, branch, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "kept.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commitInTree(f, path, "kept.txt")
	child := strings.TrimSpace(gitOut(f, path, "rev-parse", "HEAD"))
	task.Attempt = 2
	_, toBranch := f.e.taskTree(task, 2)
	p := openPrepare(t, f, task, path, base)
	writeJournal(t, f, p, branch, toBranch, child)
	if err := f.db.FinishRun(f.ctx, p, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return f, task, path, base, child
}

func commitInTree(f *fixture, path, name string) {
	if _, ok := f.git.(*fakeGit); ok {
		if _, err := f.git.Capture(f.ctx, path, gitops.Message{Summary: "record " + name, Task: "g1/t1", Attempt: 1, Round: 1}); err != nil {
			f.t.Fatal(err)
		}
		return
	}
	if out, err := f.git.Local(f.ctx, path, "add", name); err != nil {
		f.t.Fatalf("add %s: %v\n%s", name, err, out)
	}
	if out, err := f.git.Local(f.ctx, path, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "record "+name); err != nil {
		f.t.Fatalf("commit %s: %v\n%s", name, err, out)
	}
}

func gitOut(f *fixture, dir string, args ...string) string {
	out, err := f.git.Local(f.ctx, dir, args...)
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func TestInheritCarriesSameNumber(t *testing.T) {
	t.Parallel()
	t.Run("merge", checkSameNumberCarry)
	t.Run("conflict", checkSameNumberConflict)
}

func checkSameNumberCarry(t *testing.T) {
	f, task, path, base := seedDirtyTree(t, "notes.txt", "local\n")
	f.write("other.txt", "moved\n")
	f.gitCmd("add", "other.txt")
	f.gitCmd("commit", "-qm", "move integration head")
	f.moveMain("HEAD")
	if adopted, err := adoptSame(t, f, task, path, base); err != nil || !adopted {
		t.Fatalf("same-number carry did not inherit: %v, %v log=%s", adopted, err, f.log.String())
	}
	if !strings.Contains(gitOut(f, path, "log", "--format=%s"), "theora carry g1/t1 a1") {
		t.Fatal("same-number inherit skipped the carry commit")
	}
	if data, err := os.ReadFile(filepath.Join(path, "other.txt")); err != nil || string(data) != "moved\n" {
		t.Fatalf("merged file = %q, %v", data, err)
	}
}

func checkSameNumberConflict(t *testing.T) {
	f, task, path, base := seedDirtyTree(t, "t1.txt", "local\n")
	f.write("t1.txt", "main\n")
	f.gitCmd("add", "t1.txt")
	f.gitCmd("commit", "-qm", "conflict on integration")
	f.moveMain("HEAD")
	head := f.gitCmd("rev-parse", "HEAD")
	_, branch := f.e.taskTree(task, 1)
	id := openPrepare(t, f, task, path, base)
	a := &attemptState{task: task, worktree: path, branch: branch, round: 1, runID: id, base: base}
	adopted, err := f.e.adoptTree(f.ctx, a)
	if err != nil || !adopted || a.base != base {
		t.Fatalf("conflicting carry not inherited with old base: adopted=%v err=%v base=%s", adopted, err, a.base)
	}
	note := readHeadSync(syncEvents(t, f, id))
	if note == nil || note.Outcome != "conflict" || note.From != base || note.To != head {
		t.Fatalf("carry sync note: %+v", note)
	}
	if f.git.PendingMerge(f.ctx, path) || f.gitCmd("-C", path, "status", "--porcelain") != "" {
		t.Fatal("conflicting sync did not abort cleanly")
	}
	if data, err := os.ReadFile(filepath.Join(path, "t1.txt")); err != nil || string(data) != "local\n" {
		t.Fatalf("carried edit lost: %q %v", data, err)
	}
	if !strings.Contains(gitOut(f, path, "log", "--format=%s"), "theora carry g1/t1 a1") {
		t.Fatal("conflict path did not retain carry commit")
	}
	if f.gitCmd("rev-parse", "HEAD") != head {
		t.Fatal("conflicting sync moved integration head")
	}
}

func seedDirtyTree(t *testing.T, name, body string) (*fixture, graph.Task, string, string) {
	f := newGitFixture(t, oneTask(), nil)
	task := f.task("t1")
	task.Attempt = 1
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	path, branch := f.e.taskTree(task, 1)
	if err := f.git.AddWorktree(f.ctx, path, branch, base); err != nil {
		t.Fatal(err)
	}
	seedOwnedRun(t, f, 1, path, base)
	if err := os.WriteFile(filepath.Join(path, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return f, task, path, base
}

func adoptSame(t *testing.T, f *fixture, task graph.Task, path, base string) (bool, error) {
	_, branch := f.e.taskTree(task, 1)
	id := openPrepare(t, f, task, path, base)
	a := &attemptState{task: task, worktree: path, branch: branch, round: 1, runID: id, base: base}
	return f.e.adoptTree(f.ctx, a)
}

func TestInheritRejectsInheritedHead(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	task := f.task("t1")
	task.Attempt = 1
	base := strings.TrimSpace(f.gitCmd("rev-parse", "HEAD"))
	path, branch := f.e.taskTree(task, 1)
	if err := f.git.AddWorktree(f.ctx, path, branch, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "kept.txt"), []byte("kept\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commitInTree(f, path, "kept.txt")
	head := strings.TrimSpace(gitOut(f, path, "rev-parse", "HEAD"))
	result, err := json.Marshal(map[string]any{
		"base_commit": base,
		"inherited":   map[string]any{"attempt": 1, "head": head, "conversation": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "prepare", Worktree: path, BaseCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", string(result), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if out, err := f.git.Local(f.ctx, path, "reset", "--hard", base); err != nil {
		t.Fatalf("reset inherited head: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(path, "notes.txt"), []byte("dirty\n"), 0600); err != nil {
		t.Fatal(err)
	}
	adopted, err := adoptSame(t, f, task, path, base)
	if err != nil || adopted {
		t.Fatalf("inherited head behind HEAD adopted=%v err=%v log=%s", adopted, err, f.log.String())
	}
	requireText(t, f.log.String(), "recorded commit is not an ancestor of HEAD")
}

func TestInheritMovedHeadKeepsTalk(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 3
	f.e.deps.Limits.MaxTotalTokens = 20
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		text := requestText(req)
		if n == 0 {
			f.write("other.txt", "moved\n")
			f.commit(nil)
			f.moveMain("HEAD")
			f.write(filepath.Join(".theora", "worktrees", "g1--t1--a1", "kept.txt"), "kept\n")
			resp := response(toolCall("read_file", map[string]any{"path": "kept.txt"}))
			resp.Usage = codex.Usage{Output: 21}
			return resp, nil
		}
		if n == 1 {
			requireText(t, text, "budget granted — first direction")
			f.write(filepath.Join(".theora", "worktrees", "g1--t1--a1", "again.txt"), "again\n")
			resp := response(toolCall("read_file", map[string]any{"path": "kept.txt"}))
			resp.Usage = codex.Usage{Output: 21}
			return resp, nil
		}
		requireText(t, text, "budget granted — first direction", "budget granted — second direction")
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	for _, reason := range []string{"first direction", "second direction"} {
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
		if err := f.db.GrantBudget(f.ctx, ref(f.task("t1")), reason, "human"); err != nil {
			t.Fatal(err)
		}
	}
	f.until(func() bool { return f.provider.count("t1/implementer") >= 3 })
	if strings.Contains(f.log.String(), "inherit conversation unavailable") {
		t.Fatal("moved-head conversation was rejected")
	}
}

func TestInheritOutputOnlySurvivesRestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 2
	f.e.deps.Limits.MaxTotalTokens = 40
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("other.txt", "moved\n")
			f.commit(nil)
			f.moveMain("HEAD")
			f.write(filepath.Join(".theora", "worktrees", "g1--t1--a1", "kept.txt"), "kept\n")
			resp := response(toolCall("read_file", map[string]any{"path": "kept.txt"}))
			resp.Usage = codex.Usage{Output: 50}
			return resp, nil
		}
		if n == 1 {
			requireText(t, requestText(req), "budget granted")
			resp := response(toolCall("read_file", map[string]any{"path": "README.md"}))
			resp.Usage = codex.Usage{Input: 100, Output: 1}
			return resp, nil
		}
		if n == 2 {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		requireText(t, requestText(req), "budget granted", "# Restart")
		return writeSubmit("t1.txt", "kept\n"), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if err := f.db.GrantBudget(f.ctx, ref(f.task("t1")), "finish file", "human"); err != nil {
		t.Fatal(err)
	}
	f.until(func() bool { return f.provider.count("t1/implementer") >= 3 })
	f.cancel()
	f.waitJobs()
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	if continuedID(runsAt(f.runs("t1"), "implement")[1]) == 0 {
		t.Fatal("granted run did not persist continuation accounting")
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.done()
	if strings.Contains(f.log.String(), "invalid implement packet") {
		t.Fatal("restart rejected the inherited conversation")
	}
	if f.provider.count("t1/implementer") < 4 {
		t.Fatal("restart charged the inherited first input and did not continue")
	}
}

func outputOnlyNoted(t *testing.T, f *fixture) bool {
	for _, run := range runsAt(f.runs("t1"), "implement") {
		if run.Attempt != 2 {
			continue
		}
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if outputOnlyEvent(events) || strings.Contains(run.Result, `"output_only":true`) {
			return true
		}
	}
	return false
}
