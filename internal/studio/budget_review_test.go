package studio

import (
	"context"

	"testing"
)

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
