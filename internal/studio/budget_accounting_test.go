package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func budgetSuccessor(t *testing.T, s *Store, c LoopCommand, name, approval string, b BudgetSnapshot) LoopCommand {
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
	a.Origin.NodeRun.RunID = name
	a.Origin.NodeRun.BudgetReference = approval
	m, err = s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	return c
}

func TestBudgetOmissionForkAndNewApproval(t *testing.T) {
	s, c, port := loopFixture(t)
	b := BudgetSnapshot{Source: "request", MaxSteps: &BudgetLimit{Value: 1, Source: "request", Principal: "owner", Reason: "probe"}}
	c = budgetRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replyLoop(w, reviewTerminal) }))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	first, err := e.Execute(context.Background(), c)
	if err != nil || first.Budget.Steps != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	next := budgetSuccessor(t, s, c, "omitted", "", b)
	r, err := e.Execute(context.Background(), next)
	if err != nil || r.Outcome != "budget_exhausted" || r.Budget.InputTokens != 10 {
		t.Fatalf("%+v %v", r, err)
	}
	b.PreviousRun = c.Run
	fork := budgetSuccessor(t, s, c, "fork", "", b)
	if _, err = e.Execute(context.Background(), fork); err == nil {
		t.Fatal("stale fork accepted")
	}
	b.PreviousRun = ""
	b.MaxSteps = &BudgetLimit{Value: 2, Source: "request", Principal: "owner", Reason: "approved extension"}
	bad := budgetSuccessor(t, s, c, "reset", "", b)
	if _, err = e.Execute(context.Background(), bad); err == nil {
		t.Fatal("implicit refill accepted")
	}
	approved := budgetSuccessor(t, s, c, "approved", "approval-2", b)
	r, err = e.Execute(context.Background(), approved)
	if err != nil || r.Outcome != "completed" || r.Budget.Steps != 2 || r.Budget.InputTokens != 20 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestBudgetConcurrentClaimsAndReopen(t *testing.T) {
	s, c, _ := loopFixture(t)
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	other := budgetSuccessor(t, s, c, "branch", "", m.Admission.Budget)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan bool, 2)
	var wg sync.WaitGroup
	for i, command := range []LoopCommand{c, other} {
		wg.Add(1)
		go func(i int, command LoopCommand) {
			defer wg.Done()
			<-start
			_, fresh, err := []*Store{s, reopened}[i].beginLoop(context.Background(), command)
			results <- fresh && err == nil
		}(i, command)
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for fresh := range results {
		if fresh {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("claims=%d", winners)
	}
	for _, command := range []LoopCommand{c, other} {
		if _, _, err = reopened.beginLoop(context.Background(), command); err == nil {
			t.Fatal("interrupted allowance reused")
		}
	}
}

func TestBudgetUnknownUsageCannotResume(t *testing.T) {
	s, c, port := loopFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"id":"missing-usage"}`)) }))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	r, _ := e.Execute(context.Background(), c)
	if r.Budget == nil || len(r.Budget.Unsettled) != 1 || r.Budget.CostMicros != nil || r.Budget.ReasoningTokens != nil {
		t.Fatalf("%+v", r)
	}
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	next := budgetSuccessor(t, s, c, "unknown-next", "new-approval", m.Admission.Budget)
	if _, err := e.Execute(context.Background(), next); err == nil {
		t.Fatal("unknown usage refilled")
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var durable BudgetSummary
	if json.Unmarshal(raw, &durable) != nil || len(durable.Unsettled) != 1 {
		t.Fatal("unknown not durable")
	}
}
