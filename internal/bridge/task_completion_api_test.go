package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestCompletionInvestigationOrdering(t *testing.T) {
	for _, test := range []struct {
		name  string
		query flow.InvestigationQuery
		ready bool
	}{
		{name: "ordinary_stop_needs_analysis"},
		{name: "analysis_cap_before_new_analysis", query: flow.InvestigationQuery{AnalysisLimitReached: true}, ready: true},
		{name: "analysis_cap_after_rejection", query: flow.InvestigationQuery{AnalysisLimitReached: true, Analysis: &flow.InvestigationReceipt{}, State: flow.NodeSucceeded, Decision: &flow.InvestigationDecision{Action: "revise_plan"}}, ready: true},
		{name: "active_analysis", query: flow.InvestigationQuery{Analysis: &flow.InvestigationReceipt{}, State: flow.NodeRunning}},
		{name: "failed_analysis", query: flow.InvestigationQuery{Analysis: &flow.InvestigationReceipt{}, State: flow.NodeFailed, Wait: &flow.InvestigationWait{EffectState: "settled"}}, ready: true},
		{name: "exhausted_analysis", query: flow.InvestigationQuery{Analysis: &flow.InvestigationReceipt{}, State: flow.NodeParked, Wait: &flow.InvestigationWait{EffectState: "settled"}}, ready: true},
		{name: "resumable_analysis", query: flow.InvestigationQuery{Analysis: &flow.InvestigationReceipt{}, State: flow.NodeParked, Wait: &flow.InvestigationWait{EffectState: "settled", ResumeSupported: true}}},
		{name: "unknown_effect", query: flow.InvestigationQuery{Analysis: &flow.InvestigationReceipt{}, State: flow.NodeFailed, Wait: &flow.InvestigationWait{EffectState: "unknown", Owner: "studio", Reason: "unknown effect", NextAction: "reconcile receipt"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := flow.TaskCompletionRecoveryItem{Command: &flow.TaskCompletionRecoveryCommand{}}
			completionInvestigationWait(&item, test.query)
			if (item.Command != nil) != test.ready {
				t.Fatal(item)
			}
			if !test.ready && (item.Owner == "" || item.Reason == "" || item.WakeCondition == "") {
				t.Fatal("unnamed owner wait", item)
			}
		})
	}
}
