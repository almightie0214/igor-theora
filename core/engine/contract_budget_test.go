package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseStoredGrantRestart(t *testing.T) {
	t.Parallel()
	t.Run("implement", checkImplementGrant)
	for _, entry := range []string{"ready", "paused"} {
		t.Run("answered "+entry, func(t *testing.T) { checkAnsweredGrant(t, entry) })
	}
}

func checkImplementGrant(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	r := response(codex.Item{Kind: "message", Role: "assistant", Text: "saved conversation"})
	r.Usage = codex.Usage{Output: 7}
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, r, f.clock.Now().Add(time.Minute))
	id := stopBudget(t, f, a)
	next := grantBudget(t, f, "finish the concrete remaining work")
	spec := f.e.agentSpec(f.ctx, next, "implementer")
	if next.task.Attempt != 1 || next.round != 1 || next.worktree != a.worktree || next.continuedFrom != id || spec.Prior == nil {
		t.Fatalf("next %+v limits %+v", next, spec.Limits)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		text := itemsText(req.Items)
		if !strings.Contains(text, "saved conversation") || !strings.Contains(text, "Operator: budget granted — finish the concrete remaining work") {
			t.Errorf("lost direction/conversation: %s", text)
		}
		if data, err := os.ReadFile(filepath.Join(next.worktree, "t1.txt")); err != nil || string(data) != "partial" {
			t.Errorf("worktree: %q %v", data, err)
		}
		return writeSubmit("t1.txt", "complete"), nil
	})
	f.done()
	if len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal("grant prepared another attempt")
	}
}

func itemsText(items []codex.Item) string {
	var b strings.Builder
	for _, item := range items {
		b.WriteString(item.Text)
		b.WriteString(item.Output)
	}
	return b.String()
}

func caseStoredGrantAfterRetry(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "old"}), f.clock.Now().Add(time.Minute))
	stopBudget(t, f, a)
	a = grantBudget(t, f, "continue")
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a.task = f.task("t1")
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	stopBudget(t, f, a)
	if err := f.db.Retry(f.ctx, ref(f.task("t1")), "human", "use a different approach"); err != nil {
		t.Fatal(err)
	}
	if next, err := f.e.answeredImplement(f.ctx, f.task("t1")); err != nil || next != nil {
		t.Fatalf("old grant reused: %+v %v", next, err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a = f.e.newAttempt(f.task("t1"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if spec.Prior != nil || !strings.Contains(spec.Packet, "retry — use a different approach") {
		t.Fatalf("retry: %+v %s", spec.Limits, spec.Packet)
	}
	checkRetriedBudgetRestart(t, f, a, spec)
}

func checkRetriedBudgetRestart(t *testing.T, f *fixture, a *attemptState, spec agent.Spec) {
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet}}}, f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: "new"}), f.clock.Now().Add(time.Minute))
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.conversation == nil || !strings.Contains(itemsText(next.conversation.Items), "new") || strings.Contains(itemsText(next.conversation.Items), "old") {
		t.Fatalf("restart reused old conversation: %+v %s", next, f.log.String())
	}
}

func stopBudget(t *testing.T, f *fixture, a *attemptState) int64 {
	id := a.runID
	a.stage = "implement"
	if err := f.db.FinishRun(f.ctx, id, "failed", graph.BudgetExhausted, `{"budget":"limit"}`, a.usage, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a.runID = 0
	taskInputSQL(t, f, "UPDATE tasks SET status='blocked',blocked_reason='budget_exhausted: stored limit' WHERE goal_id='g1' AND id='t1'")
	return id
}

func seedStoredGrant(t *testing.T, f *fixture, reason string) {
	runs := runsAt(f.runs("t1"), "implement")
	if err := f.e.writeNote(f.ctx, runs[len(runs)-1].ID, map[string]any{"budget_grant": map[string]string{"by": "human", "reason": reason}}); err != nil {
		t.Fatal(err)
	}
	taskInputSQL(t, f, "UPDATE tasks SET status='ready',blocked_reason='' WHERE goal_id='g1' AND id='t1'")
}

func grantBudget(t *testing.T, f *fixture, reason string) *attemptState {
	seedStoredGrant(t, f, reason)
	next, err := f.e.answeredImplement(f.ctx, f.task("t1"))
	if err != nil || next == nil {
		t.Fatalf("continuation: %+v %v %s", next, err, f.log.String())
	}
	return next
}

func checkAnsweredGrant(t *testing.T, entry string) {
	t.Parallel()
	f, a := answeredInputStage(t)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	prepareAttemptChoices(t, f)
	f.e.deps.Limits.MaxAttempts = 1
	first := f.provider.count("t1/implementer")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		checkAnsweredInputRequest(t, f, req)
		if n > first {
			return codex.Response{}, codex.ErrContextOverflow
		}
		return response(codex.Item{Kind: "message", Role: "assistant", Text: "saved answer conversation"}), nil
	})
	if err := f.e.startPaused(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	j := f.e.active[taskKey{"g1", "t1"}]
	if j == nil {
		t.Fatal("answered implementation missing")
	}
	awaitAttempt(f, j)
	if err := f.e.collectCompleted(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.task("t1").Status != graph.Blocked {
		t.Fatal(f.task("t1"))
	}
	taskInputSQL(t, f, "UPDATE runs SET failure='budget_exhausted',result=json_set(result,'$.budget','limit') WHERE id=(SELECT MAX(id) FROM runs WHERE goal_id='g1' AND task_id='t1' AND stage='implement'); UPDATE tasks SET blocked_reason='budget_exhausted: stored limit' WHERE goal_id='g1' AND id='t1'")
	const reason = "finish concrete follow-up"
	next := grantBudget(t, f, reason)
	if entry == "paused" {
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		f.transition("t1", graph.Event{Kind: graph.UserStopped})
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkAnsweredInputRequest(t, f, req)
		text := itemsText(req.Items)
		if !strings.Contains(text, "Operator: budget granted — "+reason) || !strings.Contains(text, "saved answer conversation") {
			t.Errorf("lost grant direction/conversation: %s", text)
		}
		return writeSubmit("t1.txt", "grant complete"), nil
	})
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 3 || runs[2].Round != a.round || runs[2].Attempt != 1 || runs[2].Worktree != next.worktree || len(runsAt(f.runs("t1"), "prepare")) != 1 {
		t.Fatal(runs)
	}
}
