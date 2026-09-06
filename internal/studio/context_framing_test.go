package studio

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSharedInputFramingAdmission(t *testing.T) {
	input := ChatInput{Model: "gpt-4.1-2025-04-14", Messages: []ChatMessage{{Role: "user", Content: "<\"\n\x00한글"}}, MaxOutputTokens: 32}
	body, err := EncodeChat(input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `\u0000`) {
		t.Fatalf("missing JSON escaping: %s", body)
	}
	observation, err := MeasureContext(input, body)
	if err != nil || observation.EstimatedInputTokens != len(body) || observation.ReserveTokens != input.MaxOutputTokens+4096 {
		t.Fatalf("observation: %+v %v", observation, err)
	}
	boundary := observation.ContextTokens - observation.ReserveTokens
	if _, err = MeasureContext(input, make([]byte, boundary)); err != nil {
		t.Fatal(err)
	}
	if _, err = MeasureContext(input, make([]byte, boundary+1)); !errors.Is(err, ErrContextCapacity) {
		t.Fatalf("context overflow: %v", err)
	}
	p, err := StandardPricing(input.Model)
	if err != nil {
		t.Fatal(err)
	}
	estimated := uint64(len(body)) + 4096
	cost := microCeiling(estimated*p.InputNanoUSD + uint64(input.MaxOutputTokens)*p.OutputNanoUSD)
	zero := uint64(0)
	for _, delta := range []uint64{0, 1} {
		b := loopBudget{started: time.Now(), summary: BudgetSummary{InputTokens: 7, Limits: BudgetSnapshot{InputTokens: &BudgetLimit{Value: estimated + 7 - delta}}}}
		want := ""
		if delta != 0 {
			want = "token_limit"
		}
		if got := b.stop(input); got != want {
			t.Fatalf("token boundary %d: %q", delta, got)
		}
		b.summary = BudgetSummary{CostMicros: &zero, Limits: BudgetSnapshot{Pricing: &p, CostMicros: &BudgetLimit{Value: cost - delta}}}
		want = ""
		if delta != 0 {
			want = "cost_limit"
		}
		if got := b.stop(input); got != want {
			t.Fatalf("cost boundary %d: %q", delta, got)
		}
	}
}
