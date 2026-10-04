package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"

	"testing"
)

func preparedBudgetRun(t *testing.T, s *Store, c CodexDispatchCommand, attempt uint64, previous AgentRunID, retired ...bool) CodexDispatchCommand {
	t.Helper()
	ctx := context.Background()
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	priorExecution := a.Origin.WorkExecution.RunID
	a.Origin.WorkExecution.RunID = fmt.Sprintf("budget-run-%d", attempt)
	// This fixture chooses a fresh prepared conversation while retaining the
	// original cumulative account; it does not silently reuse a purpose key.
	a.Origin.WorkExecution.ContextSourceRun = ""
	a.Origin.WorkExecution.SelectedSession, a.Origin.WorkExecution.SessionPreparation, a.Origin.WorkExecution.SelectionCommand = "", "", ""
	a.Origin.WorkExecution.SelectionRevision, a.Origin.WorkExecution.SessionHandoffDigest = 0, [32]byte{}
	if len(retired) != 0 && retired[0] {
		a.Origin.WorkExecution.ReplacedRuns = append(a.Origin.WorkExecution.ReplacedRuns, priorExecution)
	} else {
		a.Origin.WorkExecution.BudgetReference = fmt.Sprintf("approval-%d", attempt)
	}
	a.Origin.WorkExecution.RemainingWork = "finish native review"
	a.Budget.PreviousRun = previous
	crew, err := CaptureCrewMaterial(a.Crew, sha256.Sum256(a.Crew))
	if err != nil {
		t.Fatal(err)
	}
	next, err := admitSessionFixture(s, ctx, AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: a.Budget})
	if err != nil {
		t.Fatal("prepared budget admission", err)
	}
	c.Run = next.ID
	r := c.Request
	r.Session = next.Admission.Session
	r.ID = fmt.Sprintf("%s-inv-1", c.Run)
	r.Instructions = nil
	r.Content = r.Content[len(r.Content)-1:]
	v, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: r})
	if err != nil {
		t.Fatal("prepared budget context", err)
	}
	c.Request, c.ContextView = *v.Invocation, v.ID
	return c
}

func invocationBudgetDispatch(s *Store, c CodexDispatchCommand, endpoint string, settle func(context.Context, CallOperation, DispatchEvidence) error) InvocationDispatch {
	executor := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: settle})
	executor.transport.endpoint = endpoint
	var mappings []NativeCallMapping
	return func(ctx context.Context, input InvocationRequest) (string, error) {
		selection, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: input.ID, Dispatch: input.ID + "-http"})
		if err != nil {
			return "", err
		}
		command := c
		command.Selection = selection.ID
		command.Request = input
		command.Mappings = mappings
		out, err := executor.Dispatch(ctx, command)
		if out.OAuth != nil {
			mappings = append(mappings, out.Invocation.Mappings...)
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
	dispatch := invocationBudgetDispatch(s, c, server.URL, func(context.Context, CallOperation, DispatchEvidence) error { return ErrConflict })
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "native-budget", WindowSteps: 2}}
	agent := NewAgentExecutor(s, ExecutionAuthority{})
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
