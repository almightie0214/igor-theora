package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func (s *claimSettlement) settleDevelopment(ctx context.Context, root flow.Root, _ flow.ExecutionRequest, c flow.SettleCommand, assignment flow.NodeID) (flow.SettleReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt, err := root.SettleDevelopmentResult(ctx, c, assignment)
	if err == nil {
		s.completed = true
	}
	return receipt, err
}
