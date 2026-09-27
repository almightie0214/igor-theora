package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"

	"testing"
)

func preparedBudgetRun(t *testing.T, s *Store, c CodexDispatchCommand, attempt uint64, previous AgentRunID) CodexDispatchCommand {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	a.Origin.NodeRun.RunID = fmt.Sprintf("budget-run-%d", attempt)
	a.Origin.NodeRun.BudgetReference = fmt.Sprintf("approval-%d", attempt)
	a.Origin.NodeRun.RemainingWork = "finish native review"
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

func invocationBudgetDispatch(s *Store, c CodexDispatchCommand, endpoint string, settle func(context.Context, ReservationResult, DispatchEvidence) error) InvocationDispatch {
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: settle})
	executor.transport.endpoint = endpoint
	reserve := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: true, Capacity: 2}, nil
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

func TestAgentLoopBudgetSettlementFailureKeepsFence(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	c = preparedBudgetRun(t, s, c, 1, "")
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { count++; fmt.Fprint(w, codecStream()) }))
	defer server.Close()
	ctx := context.Background()
	dispatch := invocationBudgetDispatch(s, c, server.URL, func(context.Context, ReservationResult, DispatchEvidence) error { return ErrConflict })
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "native-budget", WindowSteps: 2}}
	agent := NewAgentExecutor(s, ReservationPort{})
	result, err := agent.ExecutePreparedRun(ctx, command, c.Request, dispatch)
	if err == nil || result.Outcome != "interrupted" || result.Budget.Resumable {
		t.Fatalf("%+v %v", result, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw); err != nil || len(raw) != 0 {
		t.Fatal("unsettled loop sealed", err)
	}
	if _, err = agent.ExecutePreparedRun(ctx, command, c.Request, dispatch); err == nil || count != 1 {
		t.Fatal("unsettled replay", err)
	}
	next := preparedBudgetRun(t, s, c, 2, c.Run)
	command.Run = next.Run
	if _, err = agent.ExecutePreparedRun(ctx, command, next.Request, dispatch); err == nil || count != 1 {
		t.Fatal("unsettled successor", err)
	}
}
