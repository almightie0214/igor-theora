package studio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestBudgetZeroDispatchPreservesPriorCheckpoint(t *testing.T) {
	s, c, port := loopFixture(t)
	b := BudgetSnapshot{Source: "request", MaxSteps: &BudgetLimit{Value: 1, Source: "request", Principal: "owner", Reason: "probe"}}
	c = budgetRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replyLoop(w, `{"kind":"tool","tool":{"name":"workspace.write","path":"checkpoint","content":"material"}}`)
	}))
	defer server.Close()
	e := NewAgentExecutor(s, loopHTTP(s, server.URL), port)
	first, err := e.Execute(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	next := budgetSuccessor(t, s, c, "zero-dispatch", "", b)
	r, err := e.Execute(context.Background(), next)
	if err != nil || r.Progress.Step != 0 || !reflect.DeepEqual(r.Budget.Checkpoint, first.Budget.Checkpoint) || r.Budget.CheckpointRun != c.Run {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = s.ProgressCheckpoint(context.Background(), c.Lane, c.Run, r.Budget.Checkpoint.Step); err != nil {
		t.Fatal(err)
	}
}

func TestBudgetDeadlineCannotHideFailedSettlement(t *testing.T) {
	s, c, port := loopFixture(t)
	b := wallBudget(3000)
	c = budgetRun(t, s, c, b)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { replyLoop(w, reviewTerminal) }))
	defer server.Close()
	h := loopHTTP(s, server.URL)
	h.port.Settle = func(context.Context, ReservationResult, DispatchEvidence) error {
		time.Sleep(3200 * time.Millisecond)
		return errors.New("settlement unavailable")
	}
	e := NewAgentExecutor(s, h, port)
	r, err := e.Execute(context.Background(), c)
	if err == nil || r.Outcome != "budget_exhausted" || r.Budget.Resumable || len(r.Budget.SettlementUnsettled) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	next := budgetSuccessor(t, s, c, "settlement-next", "", b)
	if _, err = e.Execute(context.Background(), next); err == nil {
		t.Fatal("failed settlement released budget")
	}
}
