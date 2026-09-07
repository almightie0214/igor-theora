package studio

import (
	"context"
	"database/sql"
	"unicode/utf8"
)

// measureCodexCapacity is an explicitly opted-in local estimate, not a token
// count contract or remote output cap. Sir's full-envelope estimator is applied
// to final escaped JSON, including schemas/results, with a framing allowance.
// Headroom is either observed-percent policy or explicit local Crew policy.
func measureCodexCapacity(r InvocationRequest, wire CodexEncodedInvocation, model CatalogModel) (ContextObservation, error) {
	o := ContextObservation{Policy: r.ContextPolicy, EnvelopeBytes: len(wire.Body)}
	if !validCodexContextPolicy(r.ContextPolicy, r.LocalReserveTokens) || r.Scope.Protocol != CodexProductionRevision || !codexPrivateRequestAllowed(r) || model.Context == nil {
		return o, ErrUnavailable
	}
	if r.Budget.MaxOutputTokens != nil || r.Budget.MonetaryCap != nil {
		return o, ErrUnavailable
	}
	c := model.Context
	window := c.Window
	if window == nil {
		window = c.MaxWindow
	}
	if window == nil || !validCatalogContext(*c) {
		return o, ErrUnavailable
	}
	if *window > int64(^uint(0)>>1) {
		return o, ErrUnavailable
	}
	// bounded metadata and wire make both the arithmetic and int conversion safe.
	usable, source, err := codexUsableContext(r, *c, *window)
	if err != nil {
		return o, err
	}
	framing := 256 + 32*(len(r.Content)+len(r.Tools)+1)
	estimated := max((len(wire.Body)+2)/3, (utf8.RuneCount(wire.Body)+1)/2) + framing
	o.ContextTokens = int(*window)
	o.EstimatedInputTokens = estimated
	o.ReserveTokens = int(*window - usable)
	o.ReserveSource = source
	if len(r.Private) > 0 {
		o.PrivateContext = "unknown"
		o.EstimateScope = "encoded_envelope_only"
	}
	if len(wire.Body) > MaxCodexWireBytes || int64(estimated) > usable {
		return o, ErrContextCapacity
	}
	return o, nil
}

func codexUsableContext(r InvocationRequest, c CatalogContext, window int64) (int64, string, error) {
	if r.ContextPolicy == CodexLocalReserveContextPolicy {
		if r.LocalReserveTokens == 0 || r.LocalReserveTokens >= uint64(window) {
			return 0, "", ErrUnavailable
		}
		return window - int64(r.LocalReserveTokens), "local_crew_policy", nil
	}
	if c.EffectiveInputPercent == nil || *c.EffectiveInputPercent >= 100 {
		return 0, "", ErrUnavailable
	}
	return window * *c.EffectiveInputPercent / 100, "", nil
}

func admitCodexCapacity(ctx context.Context, tx *sql.Tx, r InvocationRequest, wire CodexEncodedInvocation) (ContextObservation, error) {
	o, err := loadCodexCatalog(ctx, tx, r.RouteRevision)
	if err != nil {
		return ContextObservation{}, err
	}
	if err = validateObservationBinding(ctx, tx, o.Binding); err != nil {
		return ContextObservation{}, err
	}
	model, err := matchCodexCatalog(o, r)
	if err != nil {
		return ContextObservation{}, err
	}
	return measureCodexCapacity(r, wire, model)
}
