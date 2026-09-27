package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// A continuation spends the retained account under its admitted supervisor,
// even after current Crew configuration changes. Claim ceilings still apply.
func (a *agentRuntime) bindTokenBudget(ctx context.Context, q flow.ExecutionRequest, b *AgentBinding, request studio.NodeRunRequest) error {
	continuing := q.ContinuationRun != "" || len(q.ReplacedRuns) != 0 || b.ImplementationPrevious != nil
	if continuing || (b.Development != nil && b.Development.Stage == flow.DevelopmentFix) {
		previous, err := a.store.WorkSession(ctx, request)
		if err == nil {
			return a.bindContinuedTokenBudget(ctx, q, b, previous)
		}
		if !errors.Is(err, sql.ErrNoRows) || q.ContinuationRun != "" {
			return err
		}
	}
	if request.FreshRecovery != nil {
		evidence, err := a.store.QueryWorkRecovery(ctx, *request.FreshRecovery)
		if err != nil {
			return err
		}
		if !evidence.FreshEligible {
			return fmt.Errorf("%s: %w", evidence.Blocker, studio.ErrConflict)
		}
		if evidence.Budget != nil {
			b.Budget = claimBudget(q.ExecutionPolicy, *evidence.Budget)
			return nil
		}
	}
	b.Budget = claimBudget(q.ExecutionPolicy, b.Budget)
	return a.bindBudgetConductor(ctx, b)
}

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
	request := *b.BudgetConductor
	if request.Agent == "" {
		current, err := a.root.crew.Query(ctx, request.Project, request.Revision)
		if err != nil {
			return err
		}
		agent, err := crew.SelectRoleAgent(current.Registry, crew.RoleBudgetConductor)
		if err != nil {
			return err
		}
		request.Agent = agent.ID
	}
	snapshot, err := a.root.crew.Resolve(ctx, request)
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
