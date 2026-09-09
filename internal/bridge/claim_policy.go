package bridge

import (
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func validClaimAdmission(q flow.ExecutionRequest) bool {
	return q.ScopeRevision != 0 && q.ExecutionPolicy.Revision != 0 && q.ExecutionPolicy.Project == q.Project
}

// Claim ceilings can tighten trusted adapter limits, never relax them or mint a
// BudgetReference. Studio retains cumulative usage and predecessor/effect fences.
func claimBudget(policy flow.ExecutionPolicyReceipt, budget studio.BudgetSnapshot) studio.BudgetSnapshot {
	// Accounting provenance identifies the ceiling authority, not a policy edit.
	// Exact policy revision, digest and operator attribution live in NodeRun's
	// immutable ExecutionPolicy evidence. Concurrency-only edits must not require
	// a new BudgetReference to continue spending the same cumulative allowance.
	source := fmt.Sprintf("flow-budget:%s", policy.Project)
	capLimit := func(limit *studio.BudgetLimit, ceiling *uint64) *studio.BudgetLimit {
		if ceiling == nil || (limit != nil && limit.Value <= *ceiling) {
			return limit
		}
		return &studio.BudgetLimit{Value: *ceiling, Source: source, Principal: "Flow", Reason: "approved execution budget ceiling"}
	}
	b := policy.Limits.Budget
	budget.MaxSteps = capLimit(budget.MaxSteps, b.MaxSteps)
	budget.InputTokens = capLimit(budget.InputTokens, b.InputTokens)
	budget.OutputTokens = capLimit(budget.OutputTokens, b.OutputTokens)
	budget.ReasoningTokens = capLimit(budget.ReasoningTokens, b.ReasoningTokens)
	budget.CostMicros = capLimit(budget.CostMicros, b.CostMicros)
	budget.WallMilliseconds = capLimit(budget.WallMilliseconds, b.WallMilliseconds)
	return budget
}
