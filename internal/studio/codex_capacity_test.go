package studio

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func capacityFixture() (InvocationRequest, CatalogModel) {
	r := codecRequest()
	r.Scope.Protocol = CodexProtocol
	r.CapabilityRevision = CodexProtocol
	r.Effort = "high"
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

func TestCodexCapacityStableBindingExcludesDynamicProjection(t *testing.T) {
	r, m := capacityFixture()
	first, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Content[0].Text = "different dynamic projection"
	second, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	binding := struct{ PrefixPresent, CachePresent, SamePrefix, SameCache, DifferentWire bool }{first.StablePrefixDigest != [32]byte{}, first.CacheBindingDigest != [32]byte{}, first.StablePrefixDigest == second.StablePrefixDigest, first.CacheBindingDigest == second.CacheBindingDigest, first.WireDigest != second.WireDigest}
	if binding != (struct{ PrefixPresent, CachePresent, SamePrefix, SameCache, DifferentWire bool }{true, true, true, true, true}) {
		t.Fatal("dynamic projection changed stable/cache binding")
	}
	observation, err := measureCodexCapacity(r, second, m)
	final := struct{ Prefix, Cache, Bytes, Estimated bool }{observation.StablePrefixDigest == second.StablePrefixDigest, observation.CacheBindingDigest == second.CacheBindingDigest, observation.EnvelopeBytes == len(second.Body), observation.EstimatedInputTokens != 0}
	if err != nil || final != (struct{ Prefix, Cache, Bytes, Estimated bool }{true, true, true, true}) {
		t.Fatal("final envelope observation incomplete", err)
	}
	r.Instructions = append(r.Instructions, "changed stable instruction")
	changed, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if changed.StablePrefixDigest == second.StablePrefixDigest || changed.CacheBindingDigest == second.CacheBindingDigest {
		t.Fatal("stable instruction did not change binding")
	}
}

func TestCodexCapacityRejectsUnprovenCombinations(t *testing.T) {
	for _, mode := range []string{"missing-window", "private", "hard-output", "money", "overflow-metadata"} {
		t.Run(mode, func(t *testing.T) {
			r, m := capacityFixture()
			var private []CodexPrivateMaterial
			switch mode {
			case "missing-window":
				m.Context.Window = nil
			case "overflow-metadata":
				*m.Context.Window = 1 << 62
			case "private":
				ref := InvocationPrivateRef{Scope: r.Scope, Reference: "private"}
				r.Private = []InvocationPrivateRef{ref}
				private = []CodexPrivateMaterial{{Ref: ref, ExactBody: []byte(`{"type":"reasoning","id":"r","encrypted_content":"opaque"}`)}}
			case "hard-output":
				n := uint64(1)
				r.Budget.MaxOutputTokens = &n
			case "money":
				n := uint64(1)
				r.Budget.MonetaryCap = &n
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

func TestCodexHardBudgetsAndUnknownRemainEnforced(t *testing.T) {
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
