package studio

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func nativeProjectionMeter(id, purpose string) InvocationMeterReceipt {
	measure := func(value uint64, inclusion string) InvocationMeasure {
		return InvocationMeasure{Value: new(value), Unit: "tokens", Inclusion: inclusion, Source: "provider/usage"}
	}
	return InvocationMeterReceipt{Invocation: id, Purpose: purpose,
		Scope: InvocationScope{Provider: "openai", Principal: "p", Model: "m", Protocol: CodexProtocol},
		Usage: InvocationUsage{Input: measure(3, "total"), Output: measure(7, "total"),
			CacheRead: measure(1, "included_in_input"), CacheWrite: measure(0, "included_in_input"), Reasoning: measure(2, "included_in_output")}}
}

func TestExecutionBudgetUsesNativeMetersWithoutChargingSubsetsTwice(t *testing.T) {
	b := BudgetSummary{InputTokens: 10, OutputTokens: 20, CostMicros: new(uint64(5))}
	observeProjectionMeters(t, &b, nativeProjectionMeter("worker", ""), nativeProjectionMeter("supervisor", "token_supervision"))
	before, _ := json.Marshal(b)
	got := publicExecutionBudget(b)
	if got.InputTokens != 16 || got.OutputTokens != 34 || got.UnknownUsage != 0 {
		t.Fatal("native usage omitted or duplicated", got)
	}
	if got.Worker.Input.Known != 3 || got.Supervisor.Input.Known != 3 {
		t.Fatal("supervisor overhead lost role ownership", got)
	}
	if got.Worker.CacheRead.Known != 1 || got.Worker.CacheRead.Inclusion != "included_in_input" {
		t.Fatal("cache subset semantics lost", got.Worker)
	}
	if got.ReasoningTokens == nil || *got.ReasoningTokens != 4 || got.CostMicros != nil || got.Cost.Used != 5 {
		t.Fatal("reasoning/currency projection fabricated usage", got)
	}
	after, _ := json.Marshal(b)
	if string(before) != string(after) {
		t.Fatal("projection mutated original accounting")
	}
}

func TestWorkflowBudgetNativeUnknownReplayAndSettlement(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "native-budget.sqlite"))
	c := manifestFixture(t, s)
	m, loop := admitWorkflowBudgetLoop(t, s, c)
	worker := nativeProjectionMeter("worker", "")
	unknown := nativeProjectionMeter("supervisor", "token_supervision")
	unknown.Usage = InvocationUsage{}
	observeProjectionMeters(t, loop.Budget, worker, unknown, worker)
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	got := assertWorkflowTokens(t, s, "workflow", 3, 7)
	if got.UnknownUsage != 1 || got.Supervisor.Input.Value != nil || got.Supervisor.CacheRead.Value != nil {
		t.Fatal("one unknown native call became zero or counted per dimension", got)
	}
	if got.Worker.CacheRead.Known != 1 || got.Worker.Input.Known != 3 {
		t.Fatal("cache charged twice", got.Worker)
	}
	if err := loop.Budget.settleInvocationMeter(nativeProjectionMeter("supervisor", "token_supervision")); err != nil {
		t.Fatal(err)
	}
	if err := s.recordBudget(t.Context(), m.ID, *loop.Budget); err != nil {
		t.Fatal(err)
	}
	settled := assertWorkflowTokens(t, s, "workflow", 6, 14)
	if settled.UnknownUsage != 0 || settled.Supervisor.Input.Known != 3 || settled.Supervisor.CacheRead.Known != 1 {
		t.Fatal("native settlement did not replace unknown contribution", settled)
	}
	if len(loop.Budget.InvocationMeters) != 2 || loop.Budget.InvocationMeters[1].Usage.Input.Value != nil {
		t.Fatal("native original evidence rewritten")
	}
}

func observeProjectionMeters(t *testing.T, budget *BudgetSummary, receipts ...InvocationMeterReceipt) {
	t.Helper()
	for _, receipt := range receipts {
		if err := budget.ObserveInvocationMeter(receipt); err != nil {
			t.Fatal(err)
		}
	}
	budget.Steps = uint64(len(budget.InvocationMeters))
}

func TestWorkflowBudgetDoesNotConfirmIncompatibleMeters(t *testing.T) {
	first, second := nativeProjectionMeter("first", ""), nativeProjectionMeter("second", "")
	second.Usage.Input.Inclusion = "exclusive"
	var totals workflowBudgetTotals
	for _, meter := range []InvocationMeterReceipt{first, second} {
		budget := publicExecutionBudget(BudgetSummary{InvocationMeters: []InvocationMeterReceipt{meter}})
		if err := replaceWorkflowBudgetTotals(&totals, workflowBudgetTotals{}, workflowBudgetContribution(workflowBudgetRecord{Budget: *budget})); err != nil {
			t.Fatal(err)
		}
	}
	got := publicWorkflowBudget("workflow", totals)
	if !got.Input.Unknown || got.Worker.Input.Value != nil || got.Worker.Input.Inclusion != "mixed" {
		t.Fatal("incompatible input meters became a confirmed total", got)
	}
}
