package studio

import (
	"math"
	"reflect"
)

// InvocationMeterReceipt is append-only accounting evidence. It deliberately
// retains scope and each measure's semantics rather than flattening providers.
// Subscription quota is owned by quota observations, not a currency conversion.
type InvocationMeterReceipt struct {
	Purpose    string          `json:"purpose,omitempty"`
	Invocation string          `json:"invocation"`
	Scope      InvocationScope `json:"scope"`
	Usage      InvocationUsage `json:"usage"`
}

type InvocationMeterTotal struct {
	Known   uint64
	Value   *uint64
	Unknown []string
}

// ObserveInvocationMeter is a pure reducer; the caller persists the resulting
// BudgetSummary with terminal settlement in the existing budget transaction.
// Replay is idempotent and contradictory evidence never overwrites history.
func (s *BudgetSummary) ObserveInvocationMeter(r InvocationMeterReceipt) error {
	if r.Invocation == "" || !validInvocationScope(r.Scope) {
		return ErrConflict
	}
	if err := validateInvocationUsage(r.Usage); err != nil {
		return err
	}
	for _, old := range s.InvocationMeters {
		if old.Invocation != r.Invocation {
			continue
		}
		if !reflect.DeepEqual(old, r) {
			return ErrConflict
		}
		return nil
	}
	// Detach pointers from the decoder's mutable buffers.
	r.Usage = cloneInvocationUsage(r.Usage)
	s.InvocationMeters = append(s.InvocationMeters, r)
	return nil
}

func cloneInvocationUsage(u InvocationUsage) InvocationUsage {
	for _, m := range []*InvocationMeasure{&u.Input, &u.Output, &u.CacheRead, &u.CacheWrite, &u.Reasoning} {
		if m.Value != nil {
			v := *m.Value
			m.Value = &v
		}
	}
	return u
}

func invocationMeasure(u InvocationUsage, dimension string) InvocationMeasure {
	switch dimension {
	case "input":
		return u.Input
	case "output":
		return u.Output
	case "cache_read":
		return u.CacheRead
	case "cache_write":
		return u.CacheWrite
	case "reasoning":
		return u.Reasoning
	default:
		return InvocationMeasure{}
	}
}

// InvocationMeterTotal sums only compatible token semantics. Unknown observations
// remain unknown even after later known usage, account rotation or a new Run.
// Actual monetary charge is unreported for the current OAuth profile; API tariff
// estimates must never enter this total or satisfy an actual monetary hard cap.
func (s BudgetSummary) InvocationMeterTotal(dimension string) InvocationMeterTotal {
	t := InvocationMeterTotal{}
	switch dimension {
	case "input", "output", "cache_read", "cache_write", "reasoning":
	default:
		t.Unknown = []string{"unreported/" + dimension}
		return t
	}
	inclusion := ""
	for _, r := range s.InvocationMeters {
		m := invocationMeasure(s.settledInvocationUsage(r), dimension)
		if m.Value == nil || m.Inclusion == "unknown" {
			t.Unknown = append(t.Unknown, r.Invocation)
			continue
		}
		if inclusion == "" {
			inclusion = m.Inclusion
		}
		if m.Inclusion != inclusion || math.MaxUint64-t.Known < *m.Value {
			t.Unknown = append(t.Unknown, r.Invocation)
			continue
		}
		t.Known += *m.Value
	}
	if len(t.Unknown) == 0 {
		v := t.Known
		t.Value = &v
	}
	return t
}

// InvocationBudgetStop is the OAuth pre-wire budget boundary. No current profile
// proves a remote output bound or actual monetary tariff. Neither local stream
// cancellation nor a local encoded-byte estimate establishes such a bound.
// This does not activate a route or replace catalog/credential admission.
func (s BudgetSummary) InvocationBudgetStop(r InvocationRequest) string {
	if r.Scope.Provider != "openai" || !codexProtocol(r.Scope.Protocol) {
		return "usage_unsettled"
	}
	if r.Budget.MonetaryCap != nil || s.Limits.CostMicros != nil {
		return "cost_limit"
	}
	if r.Budget.MaxOutputTokens != nil {
		return "token_limit"
	}
	if s.Limits.InputTokens != nil || s.Limits.OutputTokens != nil || s.Limits.ReasoningTokens != nil {
		return "token_limit"
	}
	if len(s.Unsettled) != 0 || len(s.UnsettledEffects) != 0 || len(s.SettlementUnsettled) != 0 {
		return "usage_unsettled"
	}
	if reached(s.Limits.WallMilliseconds, s.WallMilliseconds) {
		return "time_limit"
	}
	if reached(s.Limits.MaxSteps, s.Steps) {
		return "step_limit"
	}
	return ""
}

// Original unknown measurements remain immutable. A separately recorded trusted
// settlement contributes to the current projection without refilling any limit.
func (s BudgetSummary) settledInvocationUsage(original InvocationMeterReceipt) InvocationUsage {
	for _, settled := range s.InvocationSettlements {
		if settled.Invocation == original.Invocation && settled.Scope == original.Scope {
			return settled.Usage
		}
	}
	return original.Usage
}
func (s *BudgetSummary) settleInvocationMeter(receipt InvocationMeterReceipt) error {
	if err := validateInvocationUsage(receipt.Usage); err != nil {
		return err
	}
	for _, original := range s.InvocationMeters {
		if original.Invocation != receipt.Invocation {
			continue
		}
		if original.Scope != receipt.Scope {
			return ErrConflict
		}
		merged, err := mergeInvocationUsage(s.settledInvocationUsage(original), receipt.Usage)
		if err != nil {
			return err
		}
		receipt.Usage = merged
		for i, old := range s.InvocationSettlements {
			if old.Invocation == receipt.Invocation {
				s.InvocationSettlements[i] = receipt
				return nil
			}
		}
		s.InvocationSettlements = append(s.InvocationSettlements, receipt)
		return nil
	}
	return ErrConflict
}

func mergeInvocationUsage(a, b InvocationUsage) (InvocationUsage, error) {
	out := cloneInvocationUsage(a)
	dst := []*InvocationMeasure{&out.Input, &out.Output, &out.CacheRead, &out.CacheWrite, &out.Reasoning}
	src := []InvocationMeasure{b.Input, b.Output, b.CacheRead, b.CacheWrite, b.Reasoning}
	for i, next := range src {
		if next.Value == nil || next.Inclusion == "unknown" {
			continue
		}
		old := dst[i]
		if old.Value != nil && old.Inclusion != "unknown" {
			if *old.Value != *next.Value || old.Unit != next.Unit || old.Inclusion != next.Inclusion {
				return out, ErrConflict
			}
			continue
		}
		*old = next
	}
	return cloneInvocationUsage(out), validateInvocationUsage(out)
}
