package engine

import (
	"context"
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
