package studio

import (
	"math"

	"testing"
)

const reasoningModel = "gpt-5-mini-2025-08-07"

func meterBudget() BudgetSnapshot {
	p, _ := StandardPricing(reasoningModel)
	return BudgetSnapshot{Source: "meter-approval", Pricing: &p, CostMicros: &BudgetLimit{Value: 100000, Source: "operator", Principal: "owner", Reason: "meter fixture"}, ReasoningTokens: &BudgetLimit{Value: 128, Source: "operator", Principal: "owner", Reason: "meter fixture"}}
}

func TestMeterOverflowAndProvenance(t *testing.T) {
	p, _ := StandardPricing(reasoningModel)
	if _, ok := pricedTokens(p, math.MaxUint64, 0, 0); ok {
		t.Fatal("overflow accepted")
	}
	p.OutputNanoUSD = 0
	if validatePricing(&p) == nil {
		t.Fatal("forged tariff accepted")
	}
	if _, err := StandardPricing("unknown-model"); err == nil {
		t.Fatal("unknown model priced")
	}
}
