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
	assessment, err := agent.executeTokenConductor(ctx, c, httpExecutor, request)
	if err != nil || assessment.Request != request.ID || calls != 1 || attempts != 2 {
		t.Fatal(assessment.Request, calls, attempts, err)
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
