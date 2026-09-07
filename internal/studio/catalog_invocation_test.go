package studio

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// This is persisted synthetic catalog evidence, not live model/effort support.
func TestCatalogInvocationIdentity(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "catalog-invocation.sqlite"))
	defer db.Close()
	o, selection, now := catalogFixture()
	if err := s.recordCatalog(ctx, o); err != nil {
		t.Fatal(err)
	}
	route, err := s.admitCatalog(ctx, selection, now, []Capability{Text})
	if err != nil {
		t.Fatal(err)
	}
	r := invocationFixture()
	r.Scope = InvocationScope{Provider: route.Scope.Provider, Principal: route.Scope.Principal, Model: route.Model, Protocol: route.Profile}
	r.RouteRevision, r.CapabilityRevision = route.CatalogRevision, route.Profile
	r.Effort, r.LocalReserveTokens = "high", 16000
	before, digest, err := CanonicalInvocationRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("uncapped", func(t *testing.T) {
		if stop := (BudgetSummary{Steps: 1000}).InvocationBudgetStop(r); stop != "" {
			t.Fatal(stop)
		}
	})
	t.Run("encode", func(t *testing.T) {
		wire, err := EncodeCodexInvocation(r, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var body struct{ Model string }
		if err := json.Unmarshal(wire.Body, &body); err != nil || body.Model != route.Model || wire.CommonDigest != digest {
			t.Fatalf("wire identity: %+v %v", body, err)
		}
	})
	t.Run("decode", func(t *testing.T) {
		out, err := DecodeCodexInvocation(r, []byte(codecStream()))
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Mappings) != 1 || out.Mappings[0].Provider != route.Scope.Provider {
			t.Fatalf("mapping identity: %+v", out.Mappings)
		}
	})
	after, _, err := CanonicalInvocationRequest(r)
	if err != nil || string(before) != string(after) {
		t.Fatal("request identity mutated", err)
	}
}

func TestCodexInvocationRejectsForeignIdentity(t *testing.T) {
	for _, scope := range []InvocationScope{
		{Provider: "codex", Protocol: CodexProtocol},
		{Provider: "anthropic", Protocol: CodexProtocol},
		{Provider: "openai", Protocol: "fixture-v1"},
	} {
		t.Run(scope.Provider+"/"+scope.Protocol, func(t *testing.T) {
			r := codecRequest()
			r.Scope.Provider, r.Scope.Protocol = scope.Provider, scope.Protocol
			if stop := (BudgetSummary{}).InvocationBudgetStop(r); stop != "usage_unsettled" {
				t.Fatal("foreign budget identity admitted", stop)
			}
			if _, err := EncodeCodexInvocation(r, nil, nil); !errors.Is(err, ErrUnavailable) {
				t.Fatal("foreign encode identity admitted", err)
			}
			if _, err := DecodeCodexInvocation(r, []byte(codecStream())); !errors.Is(err, ErrUnavailable) {
				t.Fatal("foreign decode identity admitted", err)
			}
		})
	}
}

func TestOAuthBudgetPreservesHoldsAndHardCaps(t *testing.T) {
	cap := &BudgetLimit{Value: 10}
	for _, tc := range []struct {
		name    string
		summary BudgetSummary
		stop    string
	}{
		{"dispatch", BudgetSummary{Unsettled: []string{"dispatch"}}, "usage_unsettled"},
		{"effect", BudgetSummary{UnsettledEffects: []string{"effect"}}, "usage_unsettled"},
		{"settlement", BudgetSummary{SettlementUnsettled: []string{"settlement"}}, "usage_unsettled"},
		{"cost", BudgetSummary{Limits: BudgetSnapshot{CostMicros: cap}}, "cost_limit"},
		{"input", BudgetSummary{Limits: BudgetSnapshot{InputTokens: cap}}, "token_limit"},
		{"output", BudgetSummary{Limits: BudgetSnapshot{OutputTokens: cap}}, "token_limit"},
		{"reasoning", BudgetSummary{Limits: BudgetSnapshot{ReasoningTokens: cap}}, "token_limit"},
		{"steps", BudgetSummary{Limits: BudgetSnapshot{MaxSteps: cap}, Steps: 10}, "step_limit"},
		{"wall", BudgetSummary{Limits: BudgetSnapshot{WallMilliseconds: cap}, WallMilliseconds: 10}, "time_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if stop := tc.summary.InvocationBudgetStop(codecRequest()); stop != tc.stop {
				t.Fatalf("got %q, want %q", stop, tc.stop)
			}
		})
	}
}
