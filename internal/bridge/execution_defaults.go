package bridge

import "github.com/almightie0214/igor-theora/internal/flow"

// Defaults are a proposal for an explicit policy save, never an approval or a
// refill. Resolve both trusted ceilings before presenting the product defaults.
func executionDefaults(crew, project flow.ExecutionLimits) flow.ExecutionLimits {
	wall := uint64(3600000)
	limits := flow.ExecutionLimits{Concurrency: 1, Budget: flow.ExecutionBudget{WallMilliseconds: &wall}}
	limits.Concurrency = min(limits.Concurrency, crew.Concurrency, project.Concurrency)
	for _, ceiling := range []flow.ExecutionBudget{crew.Budget, project.Budget} {
		values := []*uint64{ceiling.MaxSteps, ceiling.InputTokens, ceiling.OutputTokens, ceiling.ReasoningTokens, ceiling.CostMicros, ceiling.WallMilliseconds}
		targets := []**uint64{&limits.Budget.MaxSteps, &limits.Budget.InputTokens, &limits.Budget.OutputTokens, &limits.Budget.ReasoningTokens, &limits.Budget.CostMicros, &limits.Budget.WallMilliseconds}
		for i, value := range values {
			if value != nil && (*targets[i] == nil || *value < **targets[i]) {
				copy := *value
				*targets[i] = &copy
			}
		}
	}
	return limits
}
