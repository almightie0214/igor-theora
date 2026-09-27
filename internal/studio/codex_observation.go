package studio

import (
	"time"
)

// decodeCodexCatalog consumes the pinned reference's models wire shape. It does
// not inherit that reference's guessed default effort/summary or snapshot status.
// Text is source-observed Responses support; admission still intersects the codec.
func decodeCodexCatalog(raw []byte, revision string, scope ObservationScope, observed time.Time) (CatalogObservation, error) {
	var wire struct {
		Models []struct {
			Slug             string   `json:"slug"`
			DisplayName      string   `json:"display_name"`
			DefaultEffort    string   `json:"default_reasoning_level"`
			DefaultTier      string   `json:"default_service_tier"`
			Window           *int64   `json:"context_window"`
			MaxWindow        *int64   `json:"max_context_window"`
			EffectivePercent *int64   `json:"effective_context_window_percent"`
			AutoCompact      *int64   `json:"auto_compact_token_limit"`
			ToolMode         *string  `json:"tool_mode"`
			InputModalities  []string `json:"input_modalities"`
			Efforts          []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Tiers []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"service_tiers"`
		} `json:"models"`
	}
	if len(raw) > 1024*1024 || strictOAuthJSON(raw, &wire) != nil {
		return CatalogObservation{}, ErrUnavailable
	}
	out := CatalogObservation{Revision: revision, Profile: CodexProtocol, Scope: scope, Source: codexModelsSource, ObservedAt: observed}
	for _, m := range wire.Models {
		model := CatalogModel{ID: m.Slug, Capabilities: []Capability{Text}}
		model.DisplayName = m.DisplayName
		model.DefaultEffort, model.DefaultTier = m.DefaultEffort, m.DefaultTier
		unit, inclusion := "", ""
		if m.AutoCompact != nil {
			// The Codex field is an input-token threshold for the serialized
			// request. Opaque private continuation still disables local Paging.
			unit, inclusion = "tokens", contextPagingFinalEnvelope
		}
		model.Context = &CatalogContext{
			Window: m.Window, MaxWindow: m.MaxWindow, EffectiveInputPercent: m.EffectivePercent,
			AutoCompact: m.AutoCompact, AutoCompactUnit: unit, AutoCompactInclusion: inclusion,
		}
		model.ToolMode, model.InputModalities = m.ToolMode, m.InputModalities
		for _, e := range m.Efforts {
			model.Efforts = append(model.Efforts, e.Effort)
		}
		// The pinned Responses profile omits service_tier for standard. Additional
		// explicit wire tier IDs are retained exactly, never translated from UI fast.
		model.Tiers = []string{""}
		for _, tier := range m.Tiers {
			model.Tiers = append(model.Tiers, tier.ID)
			model.TierOptions = append(model.TierOptions, CatalogTier{tier.ID, tier.Name, tier.Description})
		}
		out.Models = append(out.Models, model)
	}
	return out, validateCatalog(out)
}

// decodeCodexQuota supports only the pinned snake_case shape. Unreported windows
// and percentages stay unknown; ambiguous compatibility aliases are not guessed.
func decodeCodexQuota(raw []byte, revision string, scope ObservationScope, observed time.Time) (QuotaObservation, error) {
	type window struct {
		Percent *float64 `json:"used_percent"`
		Seconds *int64   `json:"limit_window_seconds"`
		Reset   *int64   `json:"reset_at"`
	}
	var wire struct {
		Rate *struct {
			Primary   *window `json:"primary_window"`
			Secondary *window `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if len(raw) > 1024*1024 || strictOAuthJSON(raw, &wire) != nil || wire.Rate == nil {
		return QuotaObservation{}, ErrUnavailable
	}
	out := QuotaObservation{Revision: revision, Scope: scope, Source: codexQuotaSource, ObservedAt: observed}
	for i, w := range []*window{wire.Rate.Primary, wire.Rate.Secondary} {
		if w == nil {
			continue
		}
		if !validUsedPercent(w.Percent) {
			return QuotaObservation{}, ErrUnavailable
		}
		normalized := QuotaWindow{Name: []string{"primary", "secondary"}[i], UsedPercent: w.Percent}
		if w.Seconds != nil {
			if *w.Seconds <= 0 || *w.Seconds > 31536000 {
				return QuotaObservation{}, ErrUnavailable
			}
			normalized.Duration = time.Duration(*w.Seconds) * time.Second
		}
		if w.Reset != nil {
			if *w.Reset <= 0 || *w.Reset > 253402300799 {
				return QuotaObservation{}, ErrUnavailable
			}
			normalized.ResetAt = time.Unix(*w.Reset, 0).UTC()
		}
		out.Windows = append(out.Windows, normalized)
	}
	return out, nil
}
