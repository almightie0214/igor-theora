package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func stopBudget(t *testing.T, f *fixture, a *attemptState) int64 {
	id := a.runID
	a.stage = "implement"
	result := f.e.fail(f.ctx, a, &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"})
	if result.err != nil {
		t.Fatal(result.err)
	}
	f.transition("t1", result.event)
	return id
}

func grantBudget(t *testing.T, f *fixture, reason string) *attemptState {
	if err := f.db.GrantBudget(f.ctx, ref(f.task("t1")), reason, "human"); err != nil {
		t.Fatal(err)
	}
	next, err := f.e.answeredImplement(f.ctx, f.task("t1"))
	if err != nil || next == nil {
		t.Fatalf("continuation: %+v %v %s", next, err, f.log.String())
	}
	return next
}

func TestBudgetLimitBlocksWithoutAttempt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 100
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		r := response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "working"}))
		r.Usage = codex.Usage{Output: 101}
		return r, nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	task := f.task("t1")
	if task.Attempt != 1 || !strings.HasPrefix(task.BlockedReason, "budget_exhausted: tokens=101/100 duration=") {
		t.Fatalf("task: %+v", task)
	}
}

func TestBudgetGrantContinuesAttempt(t *testing.T) {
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
	if next.task.Attempt != 1 || next.round != 1 || next.worktree != a.worktree || next.continuedFrom != id || spec.Limits.MaxTotalTokens != 2*f.e.deps.Limits.MaxTotalTokens-7 || spec.Limits.MaxRunDuration != 2*f.e.deps.Limits.MaxRunDuration-time.Minute {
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

func TestBudgetGrantNoteOnImplementRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	seedEmptyFix(t, f, a, "review")
	a.round = 2
	a.runID = runsAt(f.runs("t1"), "implement")[1].ID
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: f.e.agentSpec(f.ctx, a, "implementer").Packet}}}, f.clock.Now())
	for n := 1; n <= 2; n++ {
		id := stopBudget(t, f, a)
		mid, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "maestro", Attempt: 1, Round: n, StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.GrantBudget(f.ctx, ref(f.task("t1")), "progress", "maestro"); err != nil {
			t.Fatal(err)
		}
		events, _ := f.db.Events(f.ctx, id)
		if !strings.Contains(events[len(events)-1].Payload, `"budget_grant"`) {
			t.Fatal("grant not on implement")
		}
		events, _ = f.db.Events(f.ctx, mid)
		if len(events) != 0 {
			t.Fatal("grant attached to Maestro")
		}
		next, err := f.e.answeredImplement(f.ctx, f.task("t1"))
		if err != nil || next == nil {
			t.Fatalf("entry %v", err)
		}
		if next.round != 2 || next.budgetGrants != n || f.e.agentSpec(f.ctx, next, "implementer").Limits.MaxTotalTokens != (1+n)*f.e.deps.Limits.MaxTotalTokens {
			t.Fatalf("round budget: %+v", next)
		}
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		next.task = f.task("t1")
		if err := f.e.openStage(f.ctx, next, "implement"); err != nil {
			t.Fatal(err)
		}
		a = next
	}
}

func TestBudgetGrantAfterRetry(t *testing.T) {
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
	if err := f.e.implementBudget(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	if spec.Limits.MaxTotalTokens != f.e.deps.Limits.MaxTotalTokens || spec.Limits.MaxRunDuration != f.e.deps.Limits.MaxRunDuration || !strings.Contains(spec.Packet, "retry — use a different approach") {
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
	if next == nil || next.spentTokens != 6 || next.spentDuration != time.Minute || next.budgetGrants != 0 {
		t.Fatalf("restart reused old budget: %+v %s", next, f.log.String())
	}
}

func TestBudgetSalvageBytesPerRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	counts := []int{}
	for _, body := range []string{"short", "a much longer partial edit"} {
		if err := os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		appendRestartEvent(t, f, a.runID, agent.ToolCall, toolCall("write_file", map[string]string{"path": "t1.txt", "content": body}), f.clock.Now())
		id := stopBudget(t, f, a)
		run := runByID(f.runs("t1"), id)
		var v struct {
			Bytes int `json:"salvage_bytes"`
		}
		if err := json.Unmarshal([]byte(run.Result), &v); err != nil {
			t.Fatal(err)
		}
		counts = append(counts, v.Bytes)
		if len(counts) == 2 {
			break
		}
		a = grantBudget(t, f, "progress")
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a.task = f.task("t1")
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
	}
	if counts[0] == counts[1] || counts[0] == 0 {
		t.Fatalf("per-run bytes: %v", counts)
	}
	packet, err := f.e.maestroPacket(f.ctx, f.task("t1"), f.runs("t1"))
	if err != nil || !strings.Contains(packet, "change=+") || !strings.Contains(packet, "budget_grant: human — progress") || !strings.Contains(packet, "last tool: write_file") {
		t.Fatalf("observations %v %s", err, packet)
	}
}
