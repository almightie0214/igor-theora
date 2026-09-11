package studio

import (
	"context"
	"testing"
	"time"
)

func TestM10T05OwnDeadlineIsNotCallerCancellation(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	c = nativeBudgetRun(t, s, c, 2, "")
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "deadline", WindowSteps: 2}}
	ctx := context.Background()
	initial, fresh, err := s.beginLoop(ctx, command)
	if err != nil || !fresh {
		t.Fatal(err)
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	// Expire the execution clock without cancelling the caller. Durable elapsed
	// accounting must record this no-send stop before terminal classification.
	initial.Budget.StartedAt = time.Now().Add(-121 * time.Second)
	agent := NewAgentExecutor(s, ReservationPort{})
	result, err := agent.executeNativeLoop(ctx, command, m, c.Request, func(context.Context, InvocationRequest) (string, error) {
		t.Fatal("dispatch after deadline")
		return "", ErrConflict
	}, initial, agent.finishNativeLoop, nil)
	if err != nil || result.Outcome != "budget_exhausted" || result.Budget.Reason != "time_limit" || !result.Budget.Resumable {
		t.Fatalf("deadline: %+v %v", result, err)
	}
}
