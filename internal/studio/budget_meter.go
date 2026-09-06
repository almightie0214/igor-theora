package studio

import "math"

func (b *loopBudget) meterStop(input ChatInput) string {
	s := b.summary
	if s.Limits.ReasoningTokens != nil {
		spec, err := ResolveModel("openai", input.Model, nil)
		if err != nil || !spec.Reasoning {
			return "token_limit"
		}
		if len(s.ReasoningUnsettled) != 0 || s.ReasoningTokens == nil {
			return "usage_unsettled"
		}
		if reached(s.Limits.ReasoningTokens, *s.ReasoningTokens) {
			return "token_limit"
		}
		// All completion tokens could be reasoning; reserve the whole upper bound.
		if uint64(input.MaxOutputTokens) > s.Limits.ReasoningTokens.Value-*s.ReasoningTokens {
			return "token_limit"
		}
	}
	return b.costStop(input)
}

func (b *loopBudget) costStop(input ChatInput) string {
	s := b.summary
	if s.Limits.CostMicros == nil {
		return ""
	}
	p := s.Limits.Pricing
	if p == nil || p.Model != input.Model {
		return "cost_limit"
	}
	if len(s.CostUnsettled) != 0 || s.CostMicros == nil {
		return "usage_unsettled"
	}
	if reached(s.Limits.CostMicros, *s.CostMicros) {
		return "cost_limit"
	}
	body, err := EncodeChat(input)
	if err != nil {
		return ""
	} // context/encoding admission owns malformed requests
	upper, ok := pricedTokens(*p, saturatedAdd(uint64(len(body)), inputFramingReserveTokens), 0, uint64(input.MaxOutputTokens))
	if !ok || s.CostNanoUSD > math.MaxUint64-upper {
		return "cost_limit"
	}
	if microCeiling(s.CostNanoUSD+upper) > s.Limits.CostMicros.Value {
		return "cost_limit"
	}
	return ""
}

// Optional detail absence is retained per dimension even while its cap is unset.
// Adding a cap later cannot convert that history to zero usage.
func (b *loopBudget) observeMeters(e DispatchEvidence) {
	s := &b.summary
	u := e.Output.Usage
	dispatch := s.Unsettled[len(s.Unsettled)-1]
	if u.MeterRevision != UsageMeterRevision || u.ReasoningTokens == nil {
		s.ReasoningUnsettled = append(s.ReasoningUnsettled, dispatch)
	} else {
		s.KnownReasoningTokens = saturatedAdd(s.KnownReasoningTokens, *u.ReasoningTokens)
	}
	b.observeCost(e, dispatch)
}

func (b *loopBudget) observeCost(e DispatchEvidence, dispatch string) {
	s := &b.summary
	p := s.Limits.Pricing
	u := e.Output.Usage
	if p == nil || p.Model != e.Output.Model || e.Output.ServiceTier != p.ServiceTier || u.MeterRevision != UsageMeterRevision || u.CachedTokens == nil {
		s.CostUnsettled = append(s.CostUnsettled, dispatch)
		return
	}
	amount, ok := pricedTokens(*p, uint64(u.InputTokens), *u.CachedTokens, uint64(u.OutputTokens))
	if !ok || s.CostNanoUSD > math.MaxUint64-amount {
		s.CostUnsettled = append(s.CostUnsettled, dispatch)
		return
	}
	s.CostNanoUSD += amount
}

// deriveMeters is the sole projection of known subtotals into nullable totals.
// A pending whole-response observation makes both dimensions unknown.
func (b *loopBudget) deriveMeters() {
	s := &b.summary
	s.CostMicros, s.ReasoningTokens = nil, nil
	if len(s.Unsettled) != 0 {
		return
	}
	if len(s.CostUnsettled) == 0 {
		value := microCeiling(s.CostNanoUSD)
		s.CostMicros = &value
	}
	if len(s.ReasoningUnsettled) == 0 {
		value := s.KnownReasoningTokens
		s.ReasoningTokens = &value
	}
}

func (b *loopBudget) cappedMeterUnknown() bool {
	s := b.summary
	return (s.Limits.CostMicros != nil && s.CostMicros == nil) || (s.Limits.ReasoningTokens != nil && s.ReasoningTokens == nil)
}

func (b *loopBudget) meterExceeded() string {
	s := b.summary
	for _, pair := range []struct {
		limit *BudgetLimit
		used  uint64
	}{{s.Limits.InputTokens, s.InputTokens}, {s.Limits.OutputTokens, s.OutputTokens}, {s.Limits.ReasoningTokens, s.KnownReasoningTokens}} {
		if pair.limit != nil && pair.used > pair.limit.Value {
			return "token_limit"
		}
	}
	if s.Limits.CostMicros != nil && microCeiling(s.CostNanoUSD) > s.Limits.CostMicros.Value {
		return "cost_limit"
	}
	return ""
}

// A valid completed submission may finish exactly at its allowance. An
// incomplete length-limited response needs cumulative exhaustion evidence.
func (b *loopBudget) incompleteBudgetReason(outcome ChatOutcome) string {
	if outcome != OutputLimit {
		return ""
	}
	s := b.summary
	if reached(s.Limits.InputTokens, s.InputTokens) || reached(s.Limits.OutputTokens, s.OutputTokens) || reached(s.Limits.ReasoningTokens, s.KnownReasoningTokens) {
		return "token_limit"
	}
	if reached(s.Limits.CostMicros, microCeiling(s.CostNanoUSD)) {
		return "cost_limit"
	}
	if reached(s.Limits.MaxSteps, s.Steps) {
		return "step_limit"
	}
	return ""
}
