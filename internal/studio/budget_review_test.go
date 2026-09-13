package studio

import (
	"context"

	"testing"
)

func TestCallerCancellationDuringAuthorityDoesNotSpawn(t *testing.T) {
	s, p := processFixture(t)
	c := budgetSuccessor(t, s, LoopCommand{Lane: p.Lane, Run: p.Run}, "expired-authority", "", BudgetSnapshot{Source: "fixture"})
	if _, fresh, err := s.beginLoop(context.Background(), c); err != nil || !fresh {
		t.Fatal(err)
	}
	p.Run = c.Run
	calls := 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := s.spawnProcess(ctx, p, func(ctx context.Context, _ ProcessApproval) error {
		calls++
		if calls == 2 {
			cancel()
		}
		return nil
	})
	if err != nil || r.PID != 0 || r.Activated || r.Status != ToolFailed || r.StopReason != "canceled" {
		t.Fatalf("%+v %v", r, err)
	}
}
