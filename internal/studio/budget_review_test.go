package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestBudgetLengthResponseDistinguishesCumulativeExhaustion(t *testing.T) {
	for _, cap := range []uint64{1024, 2048} {
		t.Run(fmt.Sprint(cap), func(t *testing.T) {
			s, c, port := loopFixture(t)
			b := BudgetSnapshot{Source: "request", OutputTokens: &BudgetLimit{Value: cap, Source: "request", Principal: "owner", Reason: "bounded output"}}
			c = budgetRun(t, s, c, b)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": "length-reply", "object": "chat.completion", "model": "gpt-4.1-2025-04-14", "choices": []any{map[string]any{"index": 0, "finish_reason": "length", "message": map[string]any{"role": "assistant", "content": "incomplete"}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 1024, "total_tokens": 1034}})
			}))
			defer server.Close()
			r, err := NewAgentExecutor(s, loopHTTP(s, server.URL), port).Execute(context.Background(), c)
			want := "output_limit"
			if cap == 1024 {
				want = "budget_exhausted"
			}
			if err != nil || r.Outcome != want || r.Output != nil {
				t.Fatalf("%+v %v", r, err)
			}
			if cap == 1024 && (r.Budget.Reason != "token_limit" || !r.Budget.Resumable || r.Progress.Step != 1) {
				t.Fatalf("%+v", r.Budget)
			}
		})
	}
}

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

	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	b.MaxSteps = &BudgetLimit{Value: 2, Source: "request", Principal: "owner", Reason: "approved extension"}
	third := budgetSuccessor(t, reopened, c, "third", "extension", b)
	inherited, fresh, err := reopened.beginLoop(context.Background(), third)
	if err != nil || !fresh || inherited.Budget.CheckpointRun != c.Run || !reflect.DeepEqual(inherited.Budget.Checkpoint, first.Budget.Checkpoint) {
		t.Fatalf("%+v %v", inherited, err)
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

	reopened, reopenErr := OpenStore(context.Background(), s.db)
	if reopenErr != nil {
		t.Fatal(reopenErr)
	}
	replay, replayErr := NewAgentExecutor(reopened, loopHTTP(reopened, server.URL), port).Execute(context.Background(), c)
	if replayErr != nil || !reflect.DeepEqual(r, replay) {
		t.Fatalf("replay %+v %v", replay, replayErr)
	}
	next := budgetSuccessor(t, s, c, "settlement-next", "", b)
	if _, err = e.Execute(context.Background(), next); err == nil {
		t.Fatal("failed settlement released budget")
	}
}

func TestBudgetExpiryDuringAuthorityDoesNotSpawn(t *testing.T) {
	s, p := processFixture(t)
	c := budgetSuccessor(t, s, LoopCommand{Lane: p.Lane, Run: p.Run}, "expired-authority", "", wallBudget(500))
	if _, fresh, err := s.beginLoop(context.Background(), c); err != nil || !fresh {
		t.Fatal(err)
	}
	p.Run = c.Run
	calls := 0
	r, err := s.spawnProcess(context.Background(), p, func(ctx context.Context, _ ProcessApproval) error {
		calls++
		if calls == 2 {
			<-ctx.Done()
		}
		return nil
	})
	if err != nil || r.PID != 0 || r.Activated || r.Status != ToolFailed || r.StopReason != "timeout" {
		t.Fatalf("%+v %v", r, err)
	}
}
