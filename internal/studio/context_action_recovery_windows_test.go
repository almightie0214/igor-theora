package studio

import (
	"context"
	"errors"
	"testing"
)

func TestCommonResumeNoSendContext(t *testing.T) {
	s, c, port := configuredProductionRoute(t, false, func(a *AdmissionCommand, _ *admittedRoute) {
		a.Budget.MaxSteps = &BudgetLimit{Value: 0, Source: "fixture", Principal: "fixture", Reason: "no-send probe"}
	})
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "no-send-recovery", WindowSteps: 10}}
	e := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		return errors.New("lost no-send ack")
	}})
	if _, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), command, e); err == nil {
		t.Fatal("missing lost ack")
	}
	setTestSettlement(e, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
	r, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), command, e)
	if err != nil || r.Outcome != "budget_exhausted" {
		t.Fatal("common resume did not consume no-send result", r.Outcome, err)
	}
}
