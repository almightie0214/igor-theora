package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func caseMaestroAnswersQuestion(t *testing.T) {

	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("ask_user", map[string]any{"question": "Which format?", "context": "Choose text or JSON"})), nil
		}
		return writeSubmit("t1.txt", "text\n"), nil
	})
	f.deps.Roles.Maestro.Effort, f.deps.Roles.Maestro.ServiceTier = "high", "priority"
	f.e = New(f.deps)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "# Goal", "Registered Goal JSON:", "# Task", "status: blocked", "attempt: 1", "blocked_reason: needs_input", "# History", "# Last failure", "Which format?", "Choose text or JSON", "# Usage", "# Operator messages", "# Maestro so far", "# Finish")
		if req.CacheKey != "g1/t1/maestro" || req.Effort != "high" || req.ServiceTier != "priority" {
			t.Errorf("maestro request: %+v", req)
		}
		path := filepath.Join(f.dir, ".theora", "worktrees", "maestro")
		if head := f.treeHead(path); head != f.base {
			t.Errorf("maestro head = %s", head)
		}
		if branch, _, err := f.git.Registration(f.ctx, path); err != nil || branch != "" {
			t.Errorf("maestro not detached: %s", branch)
		}
		return response(toolCall("answer", map[string]any{"text": "Use text"})), nil
	})
	f.done()
	f.waitJobs()
	runs := runsAt(f.runs("t1"), "maestro")
	if len(runs) != 1 || runs[0].Attempt != 1 || runs[0].Round != 1 || runs[0].Status != "succeeded" || runs[0].Result != `{"action":"answer","text":"Use text"}` {
		t.Fatalf("maestro runs: %+v", runs)
	}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	var next string
	for _, req := range f.provider.requests {
		if req.Model == "implementer" {
			next = requestText(req)
		}
	}
	requireText(t, next, "# Operator answer", "Which format?", "Use text")
	if _, err := os.Stat(runs[0].Worktree); !os.IsNotExist(err) {
		t.Fatalf("maestro checkout not removed: %v", err)
	}
}

func caseMaestroRetryCap(t *testing.T) {

	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("submit", map[string]any{"summary": "No changes", "tests_run": []string{}})), nil
	})
	f.provider.set("t1/maestro", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n < 3 {
			return response(toolCall("retry", map[string]any{})), nil
		}
		return response(toolCall("escalate", map[string]any{"reason": "Retry cap", "to": "human"})), nil
	})
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 3 && runs[2].Status == "succeeded"
	})
	f.waitJobs()
	count, err := f.db.CountMaestroRetries(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || count != 2 || f.provider.count("t1/implementer") != 3 || f.task("t1").Status != graph.Blocked {
		t.Fatalf("retries=%d err=%v task=%+v", count, err, f.task("t1"))
	}
	runs := runsAt(f.runs("t1"), "maestro")
	events, err := f.db.Events(f.ctx, runs[2].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		found = found || event.Kind == "tool_result" && strings.Contains(event.Payload, "already been retried twice")
	}
	if !found || !strings.Contains(runs[2].Result, "escalate") {
		t.Fatalf("third retry not rejected: %+v", events)
	}
}
