package studio

import (
	"context"
	"encoding/json"
	"math"
	"testing"
)

func TestInvocationStepCountIsTelemetry(t *testing.T) {
	request := InvocationRequest{Scope: InvocationScope{Provider: "openai", Principal: "principal", Model: "model", Protocol: CodexProtocol}}
	for _, steps := range []uint64{0, 1, 1000, math.MaxUint64} {
		if reason := (BudgetSummary{Steps: steps}).InvocationBudgetStop(request); reason != "" {
			t.Fatalf("telemetry count %d stopped execution: %s", steps, reason)
		}
	}
}

// Synthetic historical namespaces remain reducer evidence, not OAuth admission.
// Preserve these scopes rather than migrating stored receipts to an active route.
func TestInvocationBudgetMeterHistory(t *testing.T) {
	s := BudgetSummary{Identity: "scope", CheckpointRun: "prior"}
	value := uint64(7)
	known := InvocationUsage{Input: InvocationMeasure{Value: &value, Unit: "tokens", Inclusion: "total", Source: "wire/input"}}
	for i, u := range []InvocationUsage{known, {}, known} {
		if err := s.ObserveInvocationMeter(InvocationMeterReceipt{Invocation: string(rune('a' + i)), Scope: InvocationScope{Provider: "codex", Principal: "principal", Model: "model", Protocol: CodexProtocol}, Usage: u}); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.InvocationMeters) != 3 || s.Identity != "scope" || s.CheckpointRun != "prior" {
		t.Fatalf("lost history: %+v", s)
	}
	total := s.InvocationMeterTotal("input")
	if total.Known != 14 || total.Value != nil || len(total.Unknown) != 1 {
		t.Fatalf("total: %+v", total)
	}
	if err := s.ObserveInvocationMeter(s.InvocationMeters[0]); err != nil {
		t.Fatal(err)
	}
	if len(s.InvocationMeters) != 3 {
		t.Fatal("duplicate charged")
	}
	changed := s.InvocationMeters[0]
	changed.Scope.Provider = "other"
	if err := s.ObserveInvocationMeter(changed); err == nil {
		t.Fatal("identity reused")
	}
	if s.InvocationMeterTotal("actual_cost").Value != nil {
		t.Fatal("OAuth cost fabricated")
	}
}

func TestInvocationMeterDurableSuccessor(t *testing.T) {
	s, c, _ := loopFixture(t)
	ctx := context.Background()
	_, _, err := s.beginLoop(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	receipt := InvocationMeterReceipt{Invocation: "unknown", Scope: InvocationScope{Provider: "openai", Principal: "p", Model: "m", Protocol: CodexProtocol}}
	if err = b.ObserveInvocationMeter(receipt); err != nil {
		t.Fatal(err)
	}
	b.Steps++
	b.CheckpointRun = c.Run
	if err := s.recordBudget(ctx, c.Run, b); err != nil {
		t.Fatal(err)
	}
	if err = s.saveLoop(ctx, &LoopResult{Run: c.Run, Outcome: "completed", Budget: &b}); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	next := budgetSuccessor(t, reopened, c, "successor", "", b.Limits)
	if _, _, err = reopened.beginLoop(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, next.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var after BudgetSummary
	if err = json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if len(after.InvocationMeters) != 1 || after.InvocationMeterTotal("input").Value != nil || after.CheckpointRun != c.Run {
		t.Fatalf("lost durable history: %+v", after)
	}
}

func TestOAuthBudgetAdmission(t *testing.T) {
	s := BudgetSummary{}
	r := codecRequest()
	if reason := s.InvocationBudgetStop(r); reason != "" {
		t.Fatal(reason)
	}
	cap := uint64(10)
	r.Budget.MonetaryCap = &cap
	if reason := s.InvocationBudgetStop(r); reason != "cost_limit" {
		t.Fatal(reason)
	}
	r.Budget.MonetaryCap = nil
	r.Budget.MaxOutputTokens = &cap
	if reason := s.InvocationBudgetStop(r); reason != "token_limit" {
		t.Fatal(reason)
	}
}

func TestInvocationUsageUnknownMetadataAndInclusion(t *testing.T) {
	u := InvocationUsage{Reasoning: InvocationMeasure{Unit: "tokens", Inclusion: "included_in_output", Source: "wire/unreported"}}
	if err := validateInvocationUsage(u); err != nil {
		t.Fatal(err)
	}
	one, two := uint64(1), uint64(2)
	u.Output = InvocationMeasure{Value: &one, Unit: "tokens", Inclusion: "total", Source: "wire"}
	u.Reasoning.Value = &two
	if err := validateInvocationUsage(u); err == nil {
		t.Fatal("subset exceeds total")
	}
}
