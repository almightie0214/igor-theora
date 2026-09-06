package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBudgetExplicitMetersFailClosedBeforeHTTP(t *testing.T) {
	for _, metric := range []string{"input", "output", "reasoning", "cost", "time"} {
		t.Run(metric, func(t *testing.T) {
			s, c, port := loopFixture(t)
			b := BudgetSnapshot{Source: "approved"}
			limit := &BudgetLimit{Value: 1, Source: "approved", Principal: "owner", Reason: "fixture"}
			switch metric {
			case "input":
				b.InputTokens = limit
			case "output":
				b.OutputTokens = limit
			case "reasoning":
				b.ReasoningTokens = limit
			case "cost":
				b.CostMicros = limit
			case "time":
				limit.Value = 0
				b.WallMilliseconds = limit
			}
			c = budgetRun(t, s, c, b)
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unmetered/exhausted call sent") }))
			defer server.Close()
			r, _ := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
			if r.Outcome != "budget_exhausted" || r.Output != nil || r.Budget.RemainingWork == "" || r.Budget.MeterStatus == "" {
				t.Fatalf("%+v", r)
			}
			if _, err := s.ProgressCheckpoint(context.Background(), c.Lane, c.Run, 0); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBudgetApprovalCannotReplayAfterNewerApproval(t *testing.T) {
	s, c, _ := loopFixture(t)
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	b := m.Admission.Budget
	for i, ref := range []string{"first", "second", "first"} {
		next := budgetSuccessor(t, s, c, ref+string(rune('a'+i)), ref, b)
		r, fresh, err := s.beginLoop(context.Background(), next)
		if i == 2 {
			if err == nil {
				t.Fatal("old approval reused")
			}
			return
		}
		if err != nil || !fresh {
			t.Fatal(err)
		}
		r.Run = next.Run
		r.Outcome = "budget_exhausted"
		r.Budget.Steps = uint64(i + 1)
		if err = s.saveLoop(context.Background(), &r); err != nil {
			t.Fatal(err)
		}
	}
}
