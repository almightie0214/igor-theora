package bridge

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) bindBudgetConductor(ctx context.Context, b *AgentBinding) error {
	if b.Budget.Allocation == nil {
		if b.BudgetConductor != nil {
			return studio.ErrConflict
		}
		return nil
	}
	if b.BudgetConductor == nil {
		return studio.ErrUnavailable
	}
	if b.BudgetConductor.Project != b.Crew.Project {
		return studio.ErrConflict
	}
	snapshot, err := a.root.crew.Resolve(ctx, *b.BudgetConductor)
	if err != nil {
		return err
	}
	m := snapshot.Material()
	if m.Role.ID != crew.RoleBudgetConductor || len(m.Tools) != 0 || m.Agent.ID == "" {
		return studio.ErrConflict
	}
	policy := *b.Budget.Allocation
	policy.Supervisor = fmt.Sprintf("%x", m.Contract.Digest)
	b.Budget.Allocation = &policy
	b.Budget.Supervisor, err = json.Marshal(m)
	return err
}
