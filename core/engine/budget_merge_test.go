package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func engineBudgetText(core, pkg int) string {
	return fmt.Sprintf("{\n  \"core_lines\": %d,\n  \"core_package_lines\": %d,\n  \"cmd_theora_lines\": 30,\n  \"core_packages\": 12,\n  \"sqlite_tables\": 9\n}\n", core, pkg)
}

func TestE2EBudgetConflictMergesWithoutRound(t *testing.T) {
	t.Parallel()
	// Budget is deliberately absent from touches, as required by section 3.1.
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.gitCmd("add", "theora.budget.json")
	f.gitCmd("commit", "-qm", "Base budget")
	f.base = f.gitCmd("rev-parse", "HEAD")
	entered, allowSecond := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			t.Error("first task requested an extra implement round")
		}
		select {
		case <-entered:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		return writeSubmit("theora.budget.json", engineBudgetText(120, 50)), nil
	})
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			t.Error("budget conflict opened another implement round")
		}
		return writeSubmit("theora.budget.json", engineBudgetText(100, 70)), nil
	})
	f.provider.set("t2/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(entered) // The second candidate is already captured at this point.
		}
		select {
		case <-allowSecond:
			return passReview(), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	close(allowSecond)
	f.done()
	first, second := f.task("t1"), f.task("t2")
	if first.Attempt != 1 || second.Attempt != 1 {
		t.Fatalf("unexpected attempts: %+v %+v", first, second)
	}
	for _, id := range []string{"t1", "t2"} {
		runs := f.runs(id)
		if len(runsAt(runs, "implement")) != 1 {
			t.Fatalf("extra round: %+v", runs)
		}
		for _, run := range runs {
			if conflictContinue(run) != nil || run.Round != 1 {
				t.Fatalf("conflict round recorded: %+v", run)
			}
		}
	}
	firstCapture, secondCapture := runsAt(f.runs("t1"), "capture")[0], runsAt(f.runs("t2"), "capture")[0]
	if firstCapture.BaseCommit != secondCapture.BaseCommit {
		t.Fatal("tasks did not start from the same budget")
	}
	secondCandidate := runsAt(f.runs("t2"), "merge")[0].CandidateCommit
	if parents := f.gitCmd("show", "-s", "--format=%P", second.MergedCommit); parents != first.MergedCommit+" "+secondCandidate {
		t.Fatalf("not a merge commit: %s", parents)
	}
	if got := f.gitCmd("show", "goal/g1:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatal(got)
	}
	if f.gitCmd("rev-parse", "goal/g1") != second.MergedCommit {
		t.Fatal("goal branch not advanced to merged budget")
	}
	if message := f.gitCmd("show", "-s", "--format=%B", second.MergedCommit); !strings.Contains(message, "budget: max(core_lines 120, 100)") || !strings.Contains(message, "budget: max(core_package_lines 50, 70)") {
		t.Fatal(message)
	}
}

func TestE2EBudgetCaptureSyncMergesWithoutRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.gitCmd("add", "theora.budget.json")
	f.gitCmd("commit", "-qm", "Base budget")
	f.base = f.gitCmd("rev-parse", "HEAD")
	entered, allowCapture := make(chan struct{}), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			t.Error("first task requested an extra round")
		}
		select {
		case <-entered:
			return writeSubmit("theora.budget.json", engineBudgetText(120, 50)), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("t2/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			t.Error("budget capture sync opened another round")
			return writeSubmit("theora.budget.json", engineBudgetText(120, 70)), nil
		}
		close(entered) // Both tasks have prepared from the same base.
		select {
		case <-allowCapture:
			return writeSubmit("theora.budget.json", engineBudgetText(100, 70)), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("t2/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkBudgetSyncedTask(t, f, "t2", f.task("t1").MergedCommit, req)
		return passReview(), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	if len(runsAt(f.runs("t2"), "capture")) != 0 {
		t.Fatal("second capture preceded first merge")
	}
	close(allowCapture)
	f.done()
	first, second := f.task("t1"), f.task("t2")
	if first.Attempt != 1 || second.Attempt != 1 {
		t.Fatalf("unexpected attempts: %+v %+v", first, second)
	}
	if runsAt(f.runs("t1"), "implement")[0].BaseCommit != runsAt(f.runs("t2"), "implement")[0].BaseCommit {
		t.Fatal("tasks did not start from the same budget")
	}
	capture := runsAt(f.runs("t2"), "capture")[0]
	intent := readCaptureSync(syncEvents(t, f, capture.ID))
	if intent == nil || intent.To != first.MergedCommit {
		t.Fatalf("no capture sync intent: %+v", intent)
	}
	if parents := f.gitCmd("show", "-s", "--format=%P", second.MergedCommit); parents != intent.Candidate+" "+first.MergedCommit {
		t.Fatalf("wrong sync parents: %s", parents)
	}
	if got := f.gitCmd("show", "goal/g1:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatal(got)
	}
}

// Inspect the durable capture and the candidate actually gated before review.
func checkBudgetSyncedTask(t *testing.T, f *fixture, id, base string, req codex.Request) {
	runs := f.runs(id)
	if len(runsAt(runs, "implement")) != 1 {
		t.Fatal("budget-only sync requested another implement round")
	}
	for _, run := range runs {
		if conflictContinue(run) != nil || run.Round != 1 {
			t.Fatalf("conflict round recorded: %+v", run)
		}
	}
	captures := runsAt(runs, "capture")
	var value attemptRunResult
	if len(captures) == 0 || json.Unmarshal([]byte(captures[len(captures)-1].Result), &value) != nil || value.Synced == nil || value.Synced.Base != base {
		t.Fatalf("no durable synced capture: %+v", captures)
	}
	gates := runsAt(runs, "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" || gates[0].BaseCommit != base || gates[0].CandidateCommit != value.Synced.Candidate {
		t.Fatalf("final tree not gated: %+v", gates)
	}
	if got := f.gitCmd("show", gates[0].CandidateCommit+":theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatalf("gated stale budget: %s", got)
	}
	requireText(t, requestText(req), "Diff: "+base+".."+value.Synced.Candidate)
	checkBudgetSyncMessage(t, f, value.Synced.Candidate)
}

func checkBudgetSyncMessage(t *testing.T, f *fixture, candidate string) {
	message := f.gitCmd("show", "-s", "--format=%B", candidate)
	requireText(t, message,
		"budget: max(core_lines 100, 120)",
		"budget: max(core_package_lines 70, 50)",
		"budget: max(cmd_theora_lines 30, 30)",
		"budget: max(core_packages 12, 12)",
		"budget: max(sqlite_tables 9, 9)")
	if strings.Count(message, "budget: max(") != 5 {
		t.Fatalf("missing or duplicate budget notes: %s", message)
	}
}

func TestBudgetCaptureSyncRestartsWithoutRound(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"pending", "staged", "committed"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			f, g := syncFixture(t)
			intent := seedBudgetCaptureSync(t, f, point)
			a := restartSync(t, f)
			if a.captureSync == nil || *a.captureSync != intent || a.round != 1 {
				t.Fatalf("capture intent not restored: %+v", a)
			}
			// A second interruption before the replacement note must retain intent.
			a = interruptCaptureBeforeNote(t, f, a, intent)
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				t.Error("budget restart opened a conflict round")
				return writeSubmit("theora.budget.json", engineBudgetText(120, 70)), nil
			})
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				checkBudgetSyncedTask(t, f, "t1", intent.To, req)
				return passReview(), nil
			})
			out := f.e.runAttempt(f.ctx, a, false)
			if out.err != nil || out.event.Commit == "" || len(g.trees) != 0 {
				t.Fatalf("restart did not merge directly: %+v", out)
			}
			if parents := f.gitCmd("show", "-s", "--format=%P", out.event.Commit); parents != intent.Candidate+" "+intent.To {
				t.Fatalf("wrong sync parents: %s", parents)
			}
		})
	}
}

func seedBudgetCaptureSync(t *testing.T, f *fixture, point string) captureSyncNote {
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.gitCmd("add", "theora.budget.json")
	f.gitCmd("commit", "-qm", "Base budget")
	f.base = f.gitCmd("rev-parse", "HEAD")
	a := seedSubmittedAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "theora.budget.json"), []byte(engineBudgetText(100, 70)), 0600); err != nil {
		t.Fatal(err)
	}
	head := moveSyncHead(f, "theora.budget.json", engineBudgetText(120, 50))
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.captureCandidate(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	intent := captureSyncNote{From: a.base, To: head, Candidate: a.candidate}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"capture_sync": intent}); err != nil {
		t.Fatal(err)
	}
	if files, err := f.git.MergeHead(f.ctx, a.worktree, head); err != nil || strings.Join(files, ",") != "theora.budget.json" {
		t.Fatalf("no budget conflict: %v %v", files, err)
	}
	if point != "pending" {
		if solved, err := f.git.ResolveBudgetConflict(f.ctx, a.worktree); err != nil || !solved {
			t.Fatalf("budget not staged: %v %v", solved, err)
		}
	}
	if point == "committed" {
		if err := f.e.finishCaptureSync(f.ctx, a, intent); err != nil {
			t.Fatal(err)
		}
	}
	return intent
}

func budgetAndFile(body string) codex.Response {
	return response(toolCall("write_file", map[string]any{"path": "theora.budget.json", "content": engineBudgetText(120, 50)}),
		toolCall("write_file", map[string]any{"path": "t1.txt", "content": body}),
		toolCall("submit", map[string]any{"summary": "Raise budget and change file", "tests_run": []string{}}))
}

func checkPreparedBudget(t *testing.T, f *fixture, tree string) {
	if got := f.gitCmd("-C", tree, "show", ":0:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Errorf("prepare budget not staged by max: %s", got)
	}
	if files, err := f.git.ConflictFiles(f.ctx, tree); err != nil || strings.Join(files, ",") != "t1.txt" {
		t.Errorf("prepare conflicts: %v %v", files, err)
	}
	data, err := os.ReadFile(filepath.Join(tree, "t1.txt"))
	if err != nil || len(conflictLines(data)) == 0 {
		t.Errorf("other conflict not left for implementer: %s %v", data, err)
	}
}

func TestBudgetConflictRoundPrepare(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.write("t1.txt", "base\n")
	f.gitCmd("add", "-A")
	f.gitCmd("commit", "-qm", "Base budget and file")
	f.base = f.gitCmd("rev-parse", "HEAD")
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("theora.budget.json", engineBudgetText(100, 70))
			f.write("t1.txt", "upstream\n")
			f.gitCmd("add", "-A")
			f.gitCmd("commit", "-qm", "Concurrent upstream budget and file")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		}
		return passReview(), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return budgetAndFile("candidate\n"), nil
		}
		run, next := conflictRecord(t, f)
		if strings.Join(next.Files, ",") != "t1.txt" {
			t.Errorf("budget included in conflict round: %v", next.Files)
		}
		requireText(t, requestText(req), "# Merge conflict")
		checkPreparedBudget(t, f, run.Worktree)
		return writeSubmit("t1.txt", "candidate and upstream\n"), nil
	})
	f.done()
	if len(runsAt(f.runs("t1"), "implement")) != 2 {
		t.Fatal("unexpected conflict rounds")
	}
	if got := f.gitCmd("show", "goal/g1:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatal(got)
	}
}

func TestBudgetCaptureSyncLeavesOtherConflicts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.write("t1.txt", "base\n")
	f.gitCmd("add", "-A")
	f.gitCmd("commit", "-qm", "Base budget and file")
	f.base = f.gitCmd("rev-parse", "HEAD")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			moveSyncHead(f, "theora.budget.json", engineBudgetText(100, 70))
			moveSyncHead(f, "t1.txt", "upstream\n")
			return budgetAndFile("candidate\n"), nil
		}
		run, next := conflictRecord(t, f)
		if run.Stage != "capture" || strings.Join(next.Files, ",") != "t1.txt" {
			t.Fatalf("capture left budget in the conflict round: %+v %+v", run, next)
		}
		if len(runsAt(f.runs("t1"), "gate")) != 0 || len(runsAt(f.runs("t1"), "review")) != 0 {
			t.Fatal("other conflict reached gate/review")
		}
		requireText(t, requestText(req), "# Merge conflict")
		checkPreparedBudget(t, f, run.Worktree)
		return writeSubmit("t1.txt", "candidate and upstream\n"), nil
	})
	f.done()
	if len(runsAt(f.runs("t1"), "implement")) != 2 {
		t.Fatal("unexpected conflict rounds")
	}
	if got := f.gitCmd("show", "goal/g1:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatal(got)
	}
}

func TestBudgetSyncTaskPrepare(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("theora.budget.json", engineBudgetText(100, 50))
	f.write("t1.txt", "base\n")
	f.gitCmd("add", "-A")
	f.gitCmd("commit", "-qm", "Base budget and file")
	f.base = f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("push", "fixture", "main")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return budgetAndFile("candidate\n"), nil
	})
	prepareRelease(f)
	f.gitCmd("checkout", "-b", "external-budget", "main")
	f.write("theora.budget.json", engineBudgetText(100, 70))
	f.write("t1.txt", "upstream\n")
	f.gitCmd("add", "-A")
	f.gitCmd("commit", "-qm", "External budget and file")
	f.gitCmd("push", "fixture", "HEAD:main")
	f.gitCmd("checkout", "main")
	f.provider.set("sync-1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		checkPreparedBudget(t, f, filepath.Join(f.dir, ".theora", "worktrees", "g1--sync-1--a1"))
		return writeSubmit("t1.txt", "candidate and upstream\n"), nil
	})
	enableRelease(f)
	landOnce(f)
	if task := f.task("sync-1"); strings.Join(task.Touches, ",") != "t1.txt" || strings.Contains(task.Spec, "theora.budget.json") {
		t.Fatalf("budget included in sync task: %+v", task)
	}
	f.done()
	if got := f.gitCmd("show", "goal/g1:theora.budget.json"); got != strings.TrimSpace(engineBudgetText(120, 70)) {
		t.Fatal(got)
	}
}
