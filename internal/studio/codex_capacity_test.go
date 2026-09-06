package studio

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func capacityFixture() (InvocationRequest, CatalogModel) {
	r := codecRequest()
	r.Scope.Protocol = CodexProductionRevision
	r.CapabilityRevision = CodexProductionRevision
	r.Effort = "high"
	r.ContextPolicy = CodexEstimatedContextPolicy
	window, percent := int64(128000), int64(90)
	return r, CatalogModel{ID: r.Scope.Model, Context: &CatalogContext{Window: &window, EffectiveInputPercent: &percent}}
}

func TestCodexCapacityFinalEscapingSchemaAndOverflow(t *testing.T) {
	r, m := capacityFixture()
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, err := measureCodexCapacity(r, w, m)
	if err != nil {
		t.Fatal(err)
	}
	r.Tools[0].Schema = json.RawMessage(`{"type":"object","description":"` + strings.Repeat("<>&가", 400) + `"}`)
	w, err = EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	more, err := measureCodexCapacity(r, w, m)
	if err != nil || more.EstimatedInputTokens <= base.EstimatedInputTokens || more.EnvelopeBytes <= base.EnvelopeBytes || !strings.Contains(string(w.Body), `\u003c`) {
		t.Fatal("schema/escaping not measured", err)
	}
	r.Content[0].Text = strings.Repeat("large", 60000)
	w, err = EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = measureCodexCapacity(r, w, m); !errors.Is(err, ErrContextCapacity) {
		t.Fatal("overflow accepted", err)
	}
}

func TestCodexCapacityRejectsUnprovenCombinations(t *testing.T) {
	for _, mode := range []string{"missing-window", "missing-percent", "full-percent", "private", "hard-output", "money", "legacy-policy", "overflow-metadata"} {
		t.Run(mode, func(t *testing.T) {
			r, m := capacityFixture()
			var private []CodexPrivateMaterial
			switch mode {
			case "missing-window":
				m.Context.Window = nil
			case "missing-percent":
				m.Context.EffectiveInputPercent = nil
			case "full-percent":
				*m.Context.EffectiveInputPercent = 100
			case "overflow-metadata":
				*m.Context.Window = 1 << 62
			case "private":
				ref := InvocationPrivateRef{Scope: r.Scope, Reference: "private"}
				r.Private = []InvocationPrivateRef{ref}
				private = []CodexPrivateMaterial{{Ref: ref, Body: []byte(`{"type":"reasoning","id":"r","encrypted_content":"opaque"}`)}}
			case "hard-output":
				n := uint64(1)
				r.Budget.MaxOutputTokens = &n
			case "money":
				n := uint64(1)
				r.Budget.MonetaryCap = &n
			case "legacy-policy":
				r.ContextPolicy = ""
			}
			w, err := EncodeCodexInvocation(r, nil, private)
			if err == nil {
				_, err = measureCodexCapacity(r, w, m)
			}
			if err == nil {
				t.Fatal("unsupported combination admitted")
			}
		})
	}
}

func TestCodexV2HardBudgetsAndUnknownRemainEnforced(t *testing.T) {
	r, _ := capacityFixture()
	limit := &BudgetLimit{Value: 1000000}
	for _, summary := range []BudgetSummary{
		{Limits: BudgetSnapshot{InputTokens: limit}}, {Limits: BudgetSnapshot{OutputTokens: limit}}, {Limits: BudgetSnapshot{ReasoningTokens: limit}}, {Limits: BudgetSnapshot{CostMicros: limit}},
		{Unsettled: []string{"remote"}}, {UnsettledEffects: []string{"tool"}}, {SettlementUnsettled: []string{"flow"}},
	} {
		if summary.InvocationBudgetStop(r) == "" {
			t.Fatal("strict budget/unknown weakened")
		}
	}
	if (BudgetSummary{Steps: 99999}).InvocationBudgetStop(r) != "" {
		t.Fatal("hidden step ceiling")
	}
}
