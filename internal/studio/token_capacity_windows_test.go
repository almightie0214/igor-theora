package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenConductorCapacityWaitRetriesReservation(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := context.Background()
	original, attempts := reserve.Reserve, 0
	reserve.Reserve = func(ctx context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		attempts++
		if attempts == 1 {
			return ReservationResult{Binding: b, Reason: "capacity_wait"}, nil
		}
		return original(ctx, b, claim)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	if _, err := agent.executeTokenConductor(ctx, c, httpExecutor, request); !errors.Is(err, ErrAccountUnavailable) {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	assessment, err := NewAgentExecutor(reopened, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if err != nil || assessment.Request != request.ID || calls != 1 || attempts != 2 {
		t.Fatal(assessment.Request, calls, attempts, err)
	}
}

func tokenConductorFixture(t *testing.T) (*Store, LoopCommand, ReservationPort, budgetplan.Request) {
	t.Helper()
	s, dispatch, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	ctx := context.Background()
	c := LoopCommand{Lane: dispatch.Lane, Run: dispatch.Run}
	result, _, err := s.beginLoop(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(ctx, c, &result, true)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := s.Manifest(ctx, c.Lane, c.Run)
	request := budgetplan.Request{Allocation: budgetplan.Allocation{Policy: *m.Admission.Budget.Allocation}, Observation: observation}
	request.ID = request.Identity()
	request, err = s.prepareTokenAssessment(ctx, c, request)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, reserve, request
}

func TestTokenConductorRetainsUnansweredHTTPIntent(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := context.Background()
	id := "supervisor-" + request.ID
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: id, Dispatch: id + "-http"}, reserve)
	if err != nil {
		t.Fatal(err)
	}
	input, err := s.prepareTokenRequest(ctx, c, request, selected)
	if err != nil {
		t.Fatal(err)
	}
	account, err := s.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := EncodeCodexInvocation(input, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.beginOAuthDispatch(ctx, CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Prepared: account, Request: input}, wire)
	if err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	_, err = NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if !errors.Is(err, ErrRunWaiting) || calls != 0 {
		t.Fatal("unanswered intent redispatched", calls, err)
	}
	var selections int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_selections WHERE invocation=?`, id).Scan(&selections); err != nil || selections != 1 {
		t.Fatal(selections, err)
	}
}

func TestTokenSupervisionHonorsZeroStepCapBeforeReservation(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, route *admittedRoute) {
		tokenPolicyFixture(t, c, route)
		c.Budget.MaxSteps = &BudgetLimit{Value: 0, Source: "operator", Principal: "operator", Reason: "zero-call probe"}
	})
	reserve.Reserve = func(context.Context, CallBinding, CallExecutionClaim) (ReservationResult, error) {
		t.Fatal("reserved beyond explicit step cap")
		return ReservationResult{}, nil
	}
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{})
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	if err != nil || result.Outcome != "budget_exhausted" || result.Budget.Reason != "step_limit" {
		t.Fatal(result.Outcome, result.Budget, err)
	}
}
