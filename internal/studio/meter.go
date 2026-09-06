package studio

import "math"

const UsageMeterRevision = "openai-chat-usage-2026-09-06-v1"

// PricingSnapshot is a pinned standard-tier text-token tariff, in nano USD/token.
// This is token charge accounting, not an invoice (tax/credits/contracts excluded).
type PricingSnapshot struct {
	Provider, Model, Revision, Source, Currency, ServiceTier string
	InputNanoUSD, CachedNanoUSD, OutputNanoUSD               uint64
}

func StandardPricing(model string) (PricingSnapshot, error) {
	p := PricingSnapshot{Provider: "openai", Model: model, Revision: "openai-standard-text-2026-09-06-v1", Currency: "USD", ServiceTier: "default"}
	switch model {
	case "gpt-4.1-2025-04-14":
		p.Source = "https://developers.openai.com/api/docs/models/gpt-4.1"
		p.InputNanoUSD, p.CachedNanoUSD, p.OutputNanoUSD = 2000, 500, 8000
	case "gpt-5-mini-2025-08-07":
		p.Source = "https://developers.openai.com/api/docs/models/gpt-5-mini"
		p.InputNanoUSD, p.CachedNanoUSD, p.OutputNanoUSD = 250, 25, 2000
	default:
		return PricingSnapshot{}, ErrUnavailable
	}
	return p, nil
}

func validatePricing(p *PricingSnapshot) error {
	if p == nil {
		return nil
	}
	known, err := StandardPricing(p.Model)
	if err != nil || *p != known {
		return ErrConflict
	}
	return nil
}

func pricedTokens(p PricingSnapshot, input, cached, output uint64) (uint64, bool) {
	if cached > input {
		return 0, false
	}
	var sum uint64
	for _, term := range [][2]uint64{{input - cached, p.InputNanoUSD}, {cached, p.CachedNanoUSD}, {output, p.OutputNanoUSD}} {
		if term[1] != 0 && term[0] > math.MaxUint64/term[1] {
			return 0, false
		}
		value := term[0] * term[1]
		if sum > math.MaxUint64-value {
			return 0, false
		}
		sum += value
	}
	return sum, true
}

func microCeiling(nano uint64) uint64 {
	value := nano / 1000
	if nano%1000 != 0 {
		value++
	}
	return value
}
