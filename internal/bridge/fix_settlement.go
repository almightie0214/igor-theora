package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Keep planning and atomic result acceptance under the same lease-completion
// lock. Fixed successors already exist; this path never invents new bindings.
func (s *claimSettlement) settleFix(ctx context.Context, root flow.Root, c flow.SettleCommand) (flow.SettleReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := root.PlanDevelopment(ctx, c)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	receipt, err := root.SettleDevelopment(ctx, c, flow.DevelopmentExpansionApplication{Plan: plan})
	if err == nil {
		s.completed = true
	}
	return receipt, err
}
