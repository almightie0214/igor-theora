package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func budgetRun(t *testing.T, s *Store, c LoopCommand, b BudgetSnapshot) LoopCommand {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	crew, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	a.Origin.NodeRun.RunID += "-budget"
	m, err = s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	return c
}

func TestBudgetConsumptionSurvivesSuccessorAndReplay(t *testing.T) {
	s, c, port := loopFixture(t)
	limit := &BudgetLimit{Value: 1, Source: "request", Principal: "owner", Reason: "probe"}
	c = budgetRun(t, s, c, BudgetSnapshot{Source: "request", MaxSteps: limit})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"budget.txt","content":"material"}}`)
	}))
	defer server.Close()
	executor := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	result, err := executor.Execute(context.Background(), c)
	if err != nil || result.Outcome != "budget_exhausted" || result.Output != nil || result.Budget.InputTokens != 10 || result.Budget.Checkpoint.Step != 1 || !result.Budget.Resumable {
		t.Fatalf("%+v %v", result, err)
	}
	replay, err := executor.Execute(context.Background(), c)
	if err != nil || !reflect.DeepEqual(result, replay) {
		t.Fatalf("replay %+v %v", replay, err)
	}
	next := budgetRun(t, s, c, BudgetSnapshot{Source: "request", MaxSteps: limit, PreviousRun: c.Run})
	resumed, err := executor.Execute(context.Background(), next)
	if err != nil || resumed.Outcome != "budget_exhausted" || resumed.Budget.InputTokens != 10 || calls.Load() != 1 {
		t.Fatalf("successor %+v %v", resumed, err)
	}
}

func TestBudgetResourceFences(t *testing.T) {
	limit := func(v uint64) *BudgetLimit { return &BudgetLimit{Value: v} }
	for _, tc := range []struct {
		name   string
		b      BudgetSnapshot
		reason string
	}{
		{"input", BudgetSnapshot{InputTokens: limit(0)}, "token_limit"},
		{"output", BudgetSnapshot{OutputTokens: limit(0)}, "token_limit"},
		{"reasoning", BudgetSnapshot{ReasoningTokens: limit(100)}, "token_limit"},
		{"cost", BudgetSnapshot{CostMicros: limit(100)}, "cost_limit"},
		{"time", BudgetSnapshot{WallMilliseconds: limit(0)}, "time_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := loopBudget{summary: BudgetSummary{Limits: tc.b}, started: time.Now()}
			if got := b.stop(ChatInput{}); got != tc.reason {
				t.Fatal(got)
			}
		})
	}
	b := loopBudget{summary: BudgetSummary{Unsettled: []string{"lost-dispatch"}}, started: time.Now()}
	if b.stop(ChatInput{}) != "usage_unsettled" {
		t.Fatal("unknown usage erased")
	}
	r := LoopResult{}
	b.exhaust(&r, "usage_unsettled")
	if b.summary.Resumable {
		t.Fatal("unknown usage permits resume")
	}
}

func TestExplicitZeroBudgetReturnsEvidenceWithoutHTTP(t *testing.T) {
	s, c, port := loopFixture(t)
	c = budgetRun(t, s, c, BudgetSnapshot{Source: "request", MaxSteps: &BudgetLimit{Value: 0, Source: "request", Principal: "owner", Reason: "probe"}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("exhausted budget dispatched HTTP") }))
	defer server.Close()
	result, err := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
	if err != nil || result.Outcome != "budget_exhausted" {
		t.Fatalf("%+v %v", result, err)
	}
}
