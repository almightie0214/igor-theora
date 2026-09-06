package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func wallBudget(value uint64) BudgetSnapshot {
	return BudgetSnapshot{Source: "test", WallMilliseconds: &BudgetLimit{Value: value, Source: "test", Principal: "operator", Reason: "bounded fixture"}}
}

func TestBudgetHTTPDeadlineRetainsUnknownAndCheckpoint(t *testing.T) {
	s, c, port := loopFixture(t)
	c = budgetRun(t, s, c, wallBudget(3000))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(3500 * time.Millisecond)
	}))
	defer server.Close()
	r, _ := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
	if r.Outcome != "budget_exhausted" || r.Budget.Reason != "time_limit" || r.Budget.Resumable || len(r.Budget.Unsettled) != 1 || r.Progress.Invocations != 1 {
		t.Fatalf("%+v", r)
	}
	if _, err := s.ProgressCheckpoint(context.Background(), c.Lane, c.Run, r.Progress.Step); err != nil {
		t.Fatal(err)
	}
}

func TestBudgetLateHTTPReceiptCannotExecuteTool(t *testing.T) {
	s, c, port := loopFixture(t)
	c = budgetRun(t, s, c, wallBudget(3000))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"late","content":"no"}}`)
	}))
	defer server.Close()
	h := loopHTTP(s, server.URL)
	h.port.Settle = func(ctx context.Context, _ ReservationResult, _ DispatchEvidence) error {
		// Settlement is intentionally independent of the expired execution context.
		time.Sleep(3200 * time.Millisecond)
		return ctx.Err()
	}
	r, err := NewAgentExecutor(s, h, port).Execute(context.Background(), c)
	if err != nil || r.Outcome != "budget_exhausted" || len(r.Calls) != 0 || r.Budget.InputTokens != 10 || len(r.Budget.Unsettled) != 0 || !r.Budget.Resumable {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestBudgetProcessUsesDurableDeadlineAndRetainsEffect(t *testing.T) {
	s, p := processFixture(t)
	c := budgetSuccessor(t, s, LoopCommand{Lane: p.Lane, Run: p.Run}, "budget-process", "", wallBudget(1000))
	claimed, fresh, err := s.beginLoop(context.Background(), c)
	if err != nil || !fresh {
		t.Fatal(err)
	}
	p.Run = c.Run
	p.Args = []string{"-test.run=^TestProcessSlowChild$", "--", "studio-slow"}
	r, err := s.spawnProcess(context.Background(), p, func(context.Context, ProcessApproval) error { return nil })
	if err != nil || !r.Exited || r.StopReason != "timeout" || r.Status != ToolEffectUnknown || !r.DrainComplete {
		t.Fatalf("%+v %v", r, err)
	}
	b := newLoopBudget(*claimed.Budget)
	b.summary.UnsettledEffects = []string{p.Call}
	result := LoopResult{Run: c.Run, Outcome: string(EffectUnknown)}
	if err = (&AgentExecutor{store: s}).finishBudget(context.Background(), c, &result, b); err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "budget_exhausted" || result.Budget.Resumable || len(result.Budget.UnsettledEffects) != 1 {
		t.Fatalf("%+v", result)
	}
}
