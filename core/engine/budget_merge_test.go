package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func engineBudgetText(core, pkg int) string {
	return fmt.Sprintf("{\n  \"core_lines\": %d,\n  \"core_package_lines\": %d,\n  \"cmd_theora_lines\": 30,\n  \"core_packages\": 12,\n  \"sqlite_tables\": 9\n}\n", core, pkg)
}

// These scenarios formerly let implementers raise limits and merge them by max.
// Limits are now engine-owned: reject those edits before either merge path.
func TestBudgetConflictEditsOutOfScope(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2", Allowed: []string{"theora.budget.json"}}}, nil)
	f.base = f.commit(map[string]string{"theora.budget.json": engineBudgetText(100, 50)})
	f.moveMain(f.base)
	for _, id := range []string{"t1", "t2"} {
		f.provider.set(id+"/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("theora.budget.json", engineBudgetText(120, 70)), nil
			}
			requireText(t, itemsText(req.Items), "theora.budget.json is outside Task scope")
			return response(toolCall("ask_user", map[string]string{"question": "An engine grant is required."})), nil
		})
	}
	f.until(func() bool { return f.task("t1").Status == graph.Blocked && f.task("t2").Status == graph.Blocked })
	for _, id := range []string{"t1", "t2"} {
		if len(runsAt(f.runs(id), "capture")) != 0 || len(runsAt(f.runs(id), "merge")) != 0 || f.task(id).Attempt != 1 {
			t.Fatal("budget edit reached capture/merge", f.runs(id))
		}
	}
	if f.fileAt(f.publishedHead(), "theora.budget.json") != engineBudgetText(100, 50) {
		t.Fatal("published implementer limits")
	}
}

func TestBudgetCaptureSyncEditsOutOfScope(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.budget.json": engineBudgetText(100, 50)})
	f.moveMain(f.base)
	a := seedSubmittedAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "theora.budget.json"), []byte(engineBudgetText(100, 70)), 0600); err != nil {
		t.Fatal(err)
	}
	head := moveSyncHead(f, "theora.budget.json", engineBudgetText(120, 50))
	if err := f.e.capture(f.ctx, a); failure(err) != graph.ToolDenied {
		t.Fatal("capture sync accepted budget edit", err)
	}
	if f.treeHead(a.worktree) == head || len(runsAt(f.runs("t1"), "gate")) != 0 {
		t.Fatal("out-of-scope candidate synced or gated")
	}
}

func seedOldLimitSync(t *testing.T) (*fixture, *attemptState, string) {
	f, _ := syncFixture(t)
	f.base = f.commit(map[string]string{"theora.budget.json": engineBudgetText(100, 50)})
	f.moveMain(f.base)
	a := seedSubmittedAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "theora.budget.json"), []byte(engineBudgetText(100, 70)), 0600); err != nil {
		t.Fatal(err)
	}
	// A previously persisted candidate predates the new scope rule.
	candidate, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "old limit edit", Task: "g1/t1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	head := moveSyncHead(f, "theora.budget.json", engineBudgetText(120, 50))
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	intent := captureSyncNote{From: a.base, To: head, Candidate: candidate}
	if err := f.e.writeNote(f.ctx, a.runID, map[string]any{"capture_sync": intent}); err != nil {
		t.Fatal(err)
	}
	return f, a, head
}

func TestBudgetCaptureSyncRestartRejectsEdits(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"pending", "staged", "committed"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			f, a, head := seedOldLimitSync(t)
			if files, err := f.git.MergeHead(f.ctx, a.worktree, head); err != nil || strings.Join(files, ",") != "theora.budget.json" {
				t.Fatal(files, err)
			}
			if point != "pending" {
				if solved, err := f.git.ResolveBudgetConflict(f.ctx, a.worktree); err != nil || !solved {
					t.Fatal(solved, err)
				}
			}
			if point == "committed" {
				if _, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "old budget merge", Task: "g1/t1", Attempt: 1, Round: 1}); err != nil {
					t.Fatal(err)
				}
			}
			next := restartSync(t, f)
			if next.round != 1 || next.captureSync == nil {
				t.Fatal("lost capture intent", next)
			}
			if err := f.e.stage(f.ctx, next, "capture", func() error { return f.e.capture(f.ctx, next) }); failure(err) != graph.ToolDenied {
				t.Fatal("restart bypassed budget scope", err)
			}
			if len(runsAt(f.runs("t1"), "gate")) != 0 || f.publishedHead() != head {
				t.Fatal("published or gated historical limit edit")
			}
		})
	}
}

func TestBudgetConflictCandidateRejected(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.budget.json": engineBudgetText(100, 50), "t1.txt": "base\n"})
	f.moveMain(f.base)
	a := seedSubmittedAttempt(t, f)
	for name, body := range map[string]string{"theora.budget.json": engineBudgetText(120, 50), "t1.txt": "candidate\n"} {
		if err := os.WriteFile(filepath.Join(a.worktree, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	moveSyncHead(f, "theora.budget.json", engineBudgetText(100, 70))
	moveSyncHead(f, "t1.txt", "upstream\n")
	if err := f.e.capture(f.ctx, a); failure(err) != graph.ToolDenied {
		t.Fatal("candidate with budget edit reached conflict round", err)
	}
	if a.conflictTree != nil {
		t.Fatal("opened a conflict round for forbidden budget edit")
	}
}

func TestBudgetCaptureSyncAllowsMainLimits(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.budget.json": engineBudgetText(100, 50)})
	f.moveMain(f.base)
	a := seedSubmittedAttempt(t, f)
	head := moveSyncHead(f, "theora.budget.json", engineBudgetText(120, 70))
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.capture(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.base != head || f.fileAt(a.candidate, "theora.budget.json") != engineBudgetText(120, 70) {
		t.Fatal("capture did not adopt main limits")
	}
	files, err := f.git.ChangedFiles(f.ctx, a.base, a.candidate)
	if err != nil || strings.Contains(strings.Join(files, ","), "theora.budget.json") {
		t.Fatal("main limit changes treated as Task edits", files, err)
	}
}
