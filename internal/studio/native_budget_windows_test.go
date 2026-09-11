package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func nativeBudgetRun(t *testing.T, s *Store, c CodexDispatchCommand, steps uint64, previous AgentRunID) CodexDispatchCommand {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID = fmt.Sprintf("budget-run-%d", steps)
	a.Origin.NodeRun.BudgetReference = fmt.Sprintf("approval-%d", steps)
	a.Origin.NodeRun.RemainingWork = "finish native review"
	a.Budget.MaxSteps = &BudgetLimit{Value: steps, Source: "user", Principal: "operator", Reason: "approved test allowance"}
	a.Budget.PreviousRun = previous
	crew, err := CaptureCrewMaterial(a.Crew, sha256.Sum256(a.Crew))
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = next.ID
	r := c.Request
	r.ID = fmt.Sprintf("%s-inv-1", c.Run)
	r.Instructions = nil
	r.Content = r.Content[len(r.Content)-1:]
	v, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: r})
	if err != nil {
		t.Fatal(err)
	}
	c.Request, c.ContextView = *v.Invocation, v.ID
	return c
}

func nativeBudgetDispatch(s *Store, c CodexDispatchCommand, endpoint string, settle func(context.Context, ReservationResult, DispatchEvidence) error) NativeInvocationDispatch {
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: settle})
	executor.transport.endpoint = endpoint
	reserve := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{true, 0, 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{ReservationID: "reserve-" + b.Dispatch, Binding: b}, nil
	}}
	var mappings []NativeCallMapping
	return func(ctx context.Context, input InvocationRequest) (string, error) {
		selection, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http"}, reserve)
		if err != nil {
			return "", err
		}
		command := c
		command.Selection = selection.ID
		command.Request = input
		command.Mappings = mappings
		out, err := executor.Dispatch(ctx, command)
		if out.OAuth != nil {
			mappings = append(mappings, out.OAuth.Mappings...)
		}
		return out.Dispatch, err
	}
}

func TestNativeBudgetExhaustionAndApprovedSuccessor(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	c = nativeBudgetRun(t, s, c, 1, "")
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			fmt.Fprint(w, codecStream())
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	ctx := context.Background()
	dispatch := nativeBudgetDispatch(s, c, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "native-budget", WindowSteps: 2}}
	result, err := NewAgentExecutor(s, ReservationPort{}).ExecuteNative(ctx, command, c.Request, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	assertNativeBudgetExhausted(t, result, count)
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := NewAgentExecutor(reopened, ReservationPort{}).ExecuteNative(ctx, command, c.Request, dispatch)
	if err != nil || !reflect.DeepEqual(result, replay) || count != 1 {
		t.Fatal("durable exhausted replay", err)
	}
	next := nativeBudgetRun(t, reopened, c, 2, c.Run)
	command.Run = next.Run
	completed, err := NewAgentExecutor(reopened, ReservationPort{}).ExecuteNative(ctx, command, next.Request, nativeBudgetDispatch(reopened, next, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return nil }))
	if err != nil || completed.Outcome != "completed" || completed.Budget.Steps != 2 || count != 2 {
		t.Fatalf("successor %+v %v count=%d", completed, err, count)
	}
	if len(completed.Budget.InvocationMeters) != 2 {
		t.Fatal("lost inherited meters")
	}
}

func TestNativeBudgetSettlementFailureKeepsFence(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	c = nativeBudgetRun(t, s, c, 1, "")
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { count++; fmt.Fprint(w, codecStream()) }))
	defer server.Close()
	ctx := context.Background()
	dispatch := nativeBudgetDispatch(s, c, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return ErrConflict })
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "native-budget", WindowSteps: 2}}
	agent := NewAgentExecutor(s, ReservationPort{})
	result, err := agent.ExecuteNative(ctx, command, c.Request, dispatch)
	if err == nil || result.Outcome != "interrupted" || result.Budget.Resumable {
		t.Fatalf("%+v %v", result, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw); err != nil || len(raw) != 0 {
		t.Fatal("unsettled loop sealed", err)
	}
	if _, err = agent.ExecuteNative(ctx, command, c.Request, dispatch); err == nil || count != 1 {
		t.Fatal("unsettled replay", err)
	}
	next := nativeBudgetRun(t, s, c, 2, c.Run)
	command.Run = next.Run
	if _, err = agent.ExecuteNative(ctx, command, next.Request, dispatch); err == nil || count != 1 {
		t.Fatal("unsettled successor", err)
	}
}

func assertNativeBudgetExhausted(t *testing.T, r LoopResult, count int) {
	t.Helper()
	if r.Outcome != "budget_exhausted" || count != 1 || len(r.Calls) != 1 {
		t.Fatalf("%+v count=%d", r, count)
	}
	b := r.Budget
	if b == nil || b.Reason != "step_limit" || !b.Resumable || b.RemainingWork != "finish native review" {
		t.Fatalf("budget %+v", b)
	}
	if b.Checkpoint != r.Progress || b.CheckpointRun != r.Run || r.Progress.Step != 1 {
		t.Fatal("missing checkpoint")
	}
}
