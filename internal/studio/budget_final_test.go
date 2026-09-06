package studio

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestBudgetKnownUnknownKnownAcrossRuns(t *testing.T) {
	s, c, port := loopFixture(t)
	limits := meterBudget()
	limits.CostMicros, limits.ReasoningTokens = nil, nil
	c = meteredRun(t, s, c, limits)
	details := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replyMeter(w, reviewTerminal, details, "default") }))
	defer server.Close()
	var firstBytes []byte
	var firstRun AgentRunID
	for i := 0; i < 3; i++ {
		details = i != 1
		r, err := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		known := []uint64{1, 1, 2}[i]
		if r.Budget.CostNanoUSD != known*201600 || r.Budget.KnownReasoningTokens != known*80 {
			t.Fatalf("subtotal: %+v", r.Budget)
		}
		if (r.Budget.CostMicros == nil) != (i > 0) || (r.Budget.ReasoningTokens == nil) != (i > 0) {
			t.Fatalf("nullable totals: %+v", r.Budget)
		}
		if i == 0 {
			firstRun = c.Run
			if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, firstRun).Scan(&firstBytes); err != nil {
				t.Fatal(err)
			}
		}
		s, err = OpenStore(context.Background(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
		if err != nil || !reflect.DeepEqual(r, replay) {
			t.Fatalf("replay: %+v %v", replay, err)
		}
		var original []byte
		if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, firstRun).Scan(&original); err != nil || !bytes.Equal(firstBytes, original) {
			t.Fatal("original receipt changed", err)
		}
		if i < 2 {
			c = budgetSuccessor(t, s, c, fmt.Sprintf("meter-successor-%d", i), "", limits)
		}
	}
}

func TestBudgetSettlementFailureStillDecidesDeadline(t *testing.T) {
	s, c, _ := loopFixture(t)
	b := newLoopBudget(BudgetSummary{Limits: wallBudget(1), UnsettledEffects: []string{"pending"}, RemainingWork: "unfinished"})
	b.started = time.Now().Add(-time.Second)
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	r := LoopResult{Run: c.Run, Outcome: "completed", Output: &LoopOutput{}}
	err := (&AgentExecutor{store: s}).finishBudget(context.Background(), c, &r, b)
	if err == nil || r.Budget == nil || r.Outcome != "budget_exhausted" || r.Output != nil || r.Budget.Resumable || len(r.Budget.SettlementUnsettled) == 0 {
		t.Fatalf("result=%+v budget=%+v error=%v", r, r.Budget, err)
	}
}
