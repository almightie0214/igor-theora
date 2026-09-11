package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCodexPreparationPreservesBudgetStop(t *testing.T) {
	for _, kind := range []string{"step_limit", "time_limit"} {
		t.Run(kind, func(t *testing.T) { testCodexPreparationBudget(t, kind) })
	}
}

func testCodexPreparationBudget(t *testing.T, kind string) {
	t.Helper()
	s, base, port := productionRouteSetup(t, false)
	limit := &BudgetLimit{Source: "request", Principal: "operator", Reason: "explicit probe"}
	budget := BudgetSnapshot{Source: "request", MaxSteps: limit}
	if kind == "time_limit" {
		limit.Value = 1000
		budget.MaxSteps = nil
		budget.WallMilliseconds = limit
	}
	c := budgetRun(t, s, LoopCommand{Lane: base.Lane, Run: base.Run, Progress: ProgressPolicy{Revision: "probe", WindowSteps: 10}}, budget)
	reserve, first := port.Reserve, true
	port.Reserve = func(ctx context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		r, err := reserve(context.WithoutCancel(ctx), b, claim)
		if kind == "time_limit" && first {
			first = false
			<-ctx.Done()
		}
		return r, err
	}
	sends, settles := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends++ }))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, r ReservationResult, e DispatchEvidence) error {
		if !e.OAuth.NoDispatch || r.Binding.Invocation != string(c.Run)+"-inv-1" {
			t.Error("non-original no-send settlement")
		}
		settles++
		return nil
	}})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	r, err := agent.ExecuteCodex(context.Background(), c, executor)
	if err != nil || r.Outcome != "budget_exhausted" || r.Budget.Reason != kind || !r.Budget.Resumable {
		t.Fatalf("budget stop lost: outcome=%s reason=%s resumable=%v err=%v", r.Outcome, r.Budget.Reason, r.Budget.Resumable, err)
	}
	if sends != 0 || settles != 1 || r.Progress.Signal != kind {
		t.Fatal("budget evidence", sends, settles, r.Progress)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := NewAgentExecutor(reopened, port).CompleteContextPark(context.Background(), c.Lane, c.Run, r.ContextView)
	if err != nil || !reflect.DeepEqual(r, recovered) {
		t.Fatal("budget recovery changed", err)
	}
}
