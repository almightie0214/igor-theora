package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EGateFailureTriggersFixRound(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("content", "t1.txt", "corrected\n"))
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "broken\n"), nil
		}
		if len(req.Items) < 5 {
			t.Error("round one conversation was discarded")
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "gate expected corrected content")
		found := false
		for _, item := range req.Items {
			found = found || strings.Contains(item.Arguments, "broken")
		}
		if !found {
			t.Error("round one tool calls missing")
		}
		return writeSubmit("t1.txt", "corrected\n"), nil
	})
	f.done()
	runs := f.runs("t1")
	captures := runsAt(runs, "capture")
	if len(captures) != 2 || captures[1].Round != 2 {
		t.Fatalf("want two captures: %+v", captures)
	}
	if got := f.gitCmd("rev-list", "--count", f.base+"..refs/heads/goal/g1"); got != "2" {
		t.Errorf("want two candidate commits, got %s", got)
	}
	gates := runsAt(runs, "gate")
	if gates[0].Failure != graph.GateFailed || gates[1].Status != "succeeded" {
		t.Errorf("gate rounds: %+v", gates)
	}
}
func TestE2EReviewRejectionThenPass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "rejected", "Verified fixture requirement")
		if len(req.Items) != 1 {
			t.Error("reviewer conversation is not fresh")
		}
		return passReview(1), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "Check behavior")
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "evidence documented\n"}), toolCall("submit", map[string]any{"summary": "Document behavior evidence", "tests_run": []string{"fixture gate"}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Verified fixture requirement"}}})), nil
	})
	f.done()
	if f.provider.count("t1/reviewer") != 2 || f.task("t1").Attempt != 1 {
		t.Fatalf("review flow did not complete within attempt: %+v", f.task("t1"))
	}
}
func TestE2ERoundsExhaustedConsumeAttempt(t *testing.T) {
	// Each scenario runs four capture/gate cycles within one fixture wait.
	// Keep both scenarios serial and outside the package's parallel Git load.
	for _, stage := range []string{"gate", "review"} {
		t.Run(stage, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.Limits.MaxAttempts = 2
			f.deps.Limits.MaxFixRounds = 2
			if stage == "gate" {
				f.setGate(childArgs("fail"))
			}
			f.e = New(f.deps)
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				resp := writeSubmit("t1.txt", strings.Repeat("change\n", n+1))
				if n%2 == 1 && stage == "review" {
					resp.Items[1] = toolCall("submit", map[string]any{"summary": "Address review", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "fixed", "reason": "Changed implementation"}}})
				}
				return resp, nil
			})
			if stage == "review" {
				f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n%2 == 1 {
						return rejectReview(1), nil
					}
					return rejectReview(), nil
				})
			}
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			task := f.task("t1")
			if task.Attempt != 2 || task.BlockedReason != stage+map[string]string{"gate": "_failed", "review": "_rejected"}[stage] {
				t.Fatalf("wrong exhaustion: %+v", task)
			}
			if len(runsAt(f.runs("t1"), "implement")) != 4 {
				t.Error("did not use two rounds per attempt")
			}
		})
	}
}
func TestE2EEmptyCandidateFailsAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "No changes", "tests_run": []string{}})), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if f.task("t1").BlockedReason != "empty_candidate" {
		t.Fatalf("wrong failure: %+v", f.task("t1"))
	}
}
func TestE2ENoSubmitFailsAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(codex.Item{Kind: "message", Role: "assistant", Text: "The task is complete."}), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if f.task("t1").BlockedReason != "no_progress" || f.task("t1").Attempt != 1 {
		t.Fatalf("wrong failure: %+v", f.task("t1"))
	}
	if f.provider.count("t1/implementer") != 2 || len(runsAt(f.runs("t1"), "capture")) != 0 {
		t.Fatal("missing submission did not stop at the agent's empty-response limit")
	}
	if f.gitCmd("rev-parse", "main") != f.base {
		t.Fatal("missing submission advanced main")
	}
}
func TestE2EBudgetExhaustedCountsAsAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxTotalTokens = 4
	f.deps.Limits.MaxAttempts = 2
	f.e = New(f.deps)
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.Attempt != 2 || task.BlockedReason != "budget_exhausted" {
		t.Fatalf("wrong budget failure: %+v", task)
	}
}
func TestE2ENoProgress(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.deps.Limits.NoProgressWindow = 2
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("read_file", map[string]any{"path": "base.txt"})), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.BlockedReason != "no_progress" {
		t.Fatalf("wrong no-progress failure: %+v", task)
	}
	if f.provider.count("t1/implementer") != 4 {
		t.Errorf("expected warning then repeated window, calls %d", f.provider.count("t1/implementer"))
	}
}
func TestE2EMergeConflictKeepsAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	external := ""
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Merge conflict", "# Conflict files", external)
		return writeSubmit("base.txt", "combined\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("base.txt", "external\n")
			f.gitCmd("add", "base.txt")
			f.gitCmd("commit", "-qm", "External concurrent change")
			f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
			external = f.gitCmd("rev-parse", "HEAD")
		}
		return passReview(), nil
	})
	f.done()
	task := f.task("t1")
	if task.Attempt != 1 {
		t.Fatalf("conflict consumed attempt: %+v", task)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch")); !os.IsNotExist(err) {
		t.Fatalf("unexpected salvage: %v", err)
	}
	prepares := runsAt(f.runs("t1"), "implement")
	if prepares[1].BaseCommit != external {
		t.Errorf("attempt not rebased: %+v", prepares)
	}
}
