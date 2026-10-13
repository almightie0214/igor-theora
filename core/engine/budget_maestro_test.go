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

func TestE2EMaestroGrantsBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 100
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "partial"}))
			r.Usage = codex.Usage{Output: 99}
			return r, nil
		}
		if n == 1 {
			r := response(codex.Item{Kind: "message", Role: "assistant", Text: "remaining concrete work"})
			r.Usage = codex.Usage{Output: 2}
			return r, nil
		}
		if !strings.Contains(itemsText(req.Items), "Operator: budget granted — finish the file") {
			t.Errorf("grant direction absent: %s", itemsText(req.Items))
		}
		return writeSubmit("t1.txt", "done"), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("grant_budget", map[string]string{"reason": "finish the file"})), nil
	})
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[0].Attempt != runs[1].Attempt || runs[0].Round != runs[1].Round {
		t.Fatalf("grant changed attempt: %+v", runs)
	}
}

func TestMaestroCapTen(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 100
	// Each continuation consumes more than the additional grant, forcing a
	// fresh budget decision without changing the Task's attempt or round.
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		r := response(codex.Item{Kind: "message", Role: "assistant", Text: "unfinished concrete work"})
		r.Usage = codex.Usage{Output: 101}
		return r, nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("grant_budget", map[string]string{"reason": "finish the concrete work"})), nil
	})
	r := graph.TaskRef{GoalID: "g1", ID: "t1"}
	f.until(func() bool {
		seq, err := f.db.MaestroLimitSeq(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		return seq > 0
	})
	f.waitJobs()
	for i := 0; i < 3; i++ {
		f.tick()
	}
	checkBudgetMaestroDecisions(t, f)
	implement := runsAt(f.runs("t1"), "implement")
	if len(implement) != 11 || f.provider.count("t1/implementer") != 11 {
		t.Fatalf("expected eleven budget stops: %+v", implement)
	}
	for _, run := range implement {
		if run.Attempt != 1 || run.Round != 1 || run.Failure != graph.BudgetExhausted {
			t.Fatalf("budget stop changed attempt/round: %+v", run)
		}
	}
	events, err := f.db.Events(f.ctx, implement[10].ID)
	if err != nil {
		t.Fatal(err)
	}
	limitNotes := 0
	for _, event := range events {
		if event.Kind == "note" && event.Payload == `{"maestro":"limit reached"}` {
			limitNotes++
		}
	}
	task := f.task("t1")
	if limitNotes != 1 || task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "budget_exhausted: ") {
		t.Fatalf("eleventh budget stop not handed over: notes=%d task=%+v", limitNotes, task)
	}
}

func checkBudgetMaestroDecisions(t *testing.T, f *fixture) {
	maestro := runsAt(f.runs("t1"), "maestro")
	if len(maestro) != 10 || f.provider.count("t1/maestro") != 10 {
		t.Fatalf("budget decisions must use the automatic cap: %+v", maestro)
	}
	for i, run := range maestro {
		if run.Round != i+1 || run.Status != "succeeded" || !strings.Contains(run.Result, `"action":"grant_budget"`) {
			t.Fatalf("budget decision %d: %+v", i+1, run)
		}
	}
	if count, err := f.db.CountAutomaticMaestroRuns(f.ctx, ref(f.task("t1"))); err != nil || count != 10 {
		t.Fatalf("budget decisions not counted: %d %v", count, err)
	}
}

func TestBudgetMaestroRetryKeepsDirection(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 100
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "partial before retry"}))
			r.Usage = codex.Usage{Output: 99}
			return r, nil
		}
		if n == 1 {
			r := response(codex.Item{Kind: "message", Role: "assistant", Text: "unfinished budget approach"})
			r.Usage = codex.Usage{Output: 2}
			return r, nil
		}
		prior := false
		for _, item := range req.Items {
			if item.Role == "assistant" && item.Text == "unfinished budget approach" {
				prior = true
			}
		}
		if !prior || !strings.Contains(itemsText(req.Items), "retry — replace the unfinished approach") {
			t.Errorf("inherited request lost dialogue or retry direction: %s", itemsText(req.Items))
		}
		path, _ := f.e.taskTree(f.task("t1"), 1)
		data, err := os.ReadFile(filepath.Join(path, "t1.txt"))
		if err != nil || string(data) != "partial before retry" {
			t.Errorf("inherited worktree: %q %v", data, err)
		}
		return writeSubmit("t1.txt", "new approach completed"), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("retry", map[string]string{"reason": "replace the unfinished approach"})), nil
	})
	f.done()
	implement := runsAt(f.runs("t1"), "implement")
	maestro := runsAt(f.runs("t1"), "maestro")
	if len(implement) != 2 || !budgetLimit(implement[0]) || implement[1].Status != "succeeded" || len(runsAt(f.runs("t1"), "prepare")) != 2 {
		t.Fatalf("budget retry did not create a fresh execution: %+v", implement)
	}
	if len(maestro) != 1 || !strings.Contains(maestro[0].Result, `"action":"retry"`) {
		t.Fatalf("Maestro did not retry: %+v", maestro)
	}
	if f.provider.count("t1/implementer") != 3 || f.fileAt(f.remoteHead(), "t1.txt") != "new approach completed" {
		t.Fatal("retry request did not complete and publish the new approach")
	}
}

func TestMaestroRetryReason(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("retry", map[string]string{"reason": "take a simpler approach"})), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && !strings.Contains(itemsText(req.Items), "retry — take a simpler approach") {
			t.Errorf("retry direction missing: %s", itemsText(req.Items))
		}
		return writeSubmit("t1.txt", strings.Repeat("new", n+1)), nil
	})
	f.done()
}
