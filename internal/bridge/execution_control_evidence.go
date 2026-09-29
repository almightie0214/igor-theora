package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func executionTargetCertainty(refs []flow.ScopeTaskRef, runs map[flow.ScopeTaskRef][]flow.ExecutionTargetRun, budgets map[string]*studio.ExecutionBudgetObservation) (ExecutionControlObservation, ExecutionControlObservation) {
	var selected []flow.ExecutionTargetRun
	for _, ref := range refs {
		selected = append(selected, runs[ref]...)
	}
	if len(selected) == 0 {
		return ExecutionControlObservation{State: "none"}, ExecutionControlObservation{State: "none"}
	}
	effects, usage := ExecutionControlObservation{State: "settled"}, ExecutionControlObservation{State: "confirmed"}
	for _, run := range selected {
		if run.EffectState != "settled" {
			effects = ExecutionControlObservation{State: "unconfirmed", Reason: "query_exact_run_evidence"}
		}
		budget := budgets[run.Run]
		if budget == nil || budget.UnknownUsage != 0 {
			usage = ExecutionControlObservation{State: "unconfirmed", Reason: "query_exact_run_evidence"}
		}
	}
	return effects, usage
}
