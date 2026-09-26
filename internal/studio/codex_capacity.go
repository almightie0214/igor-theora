package studio

import (
	"context"
	"database/sql"
	"unicode/utf8"
)

// measureCodexCapacity is a local estimate, not a token
// count contract or remote output cap. The full-envelope estimator is applied
// to final escaped JSON, including schemas/results, with a framing allowance.
// Studio derives headroom from the pinned observation; provider percent stays missing.
func measureCodexCapacity(r InvocationRequest, wire CodexEncodedInvocation, model CatalogModel) (ContextObservation, error) {
	o := ContextObservation{Policy: "codex-serialized-system-reserve", StablePrefixDigest: wire.StablePrefixDigest, CacheBindingDigest: wire.CacheBindingDigest, EnvelopeBytes: len(wire.Body)}
	if r.Scope.Provider != "openai" || r.Scope.Protocol != CodexProtocol {
		return o, ErrUnavailable
	}
	if r.Budget.MaxOutputTokens != nil || r.Budget.MonetaryCap != nil {
		return o, ErrUnavailable
	}
	window, err := codexContextWindow(model.Context)
	if err != nil {
		return o, err
	}
	// bounded metadata and wire make both the arithmetic and int conversion safe.
	usable, source, err := codexUsableContext(window)
	if err != nil {
		return o, err
	}
	estimated := estimateCodexInput(r, wire)
	o.ContextTokens = int(window)
	o.EstimatedInputTokens = estimated
	o.ReserveTokens = int(window - usable)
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

func estimateCodexInput(r InvocationRequest, wire CodexEncodedInvocation) int {
	framing := 256 + 32*(len(r.Content)+len(r.Tools)+1)
	return max((len(wire.Body)+2)/3, (utf8.RuneCount(wire.Body)+1)/2) + framing
}

// Codex advertises a default window and a maximum permitted override. This
// adapter selects the maximum; providers without this catalog keep their own policy.
func codexContextWindow(c *CatalogContext) (int64, error) {
	if c == nil || !validCatalogContext(*c) {
		return 0, ErrUnavailable
	}
	if c.Window != nil && c.MaxWindow != nil && *c.Window > *c.MaxWindow {
		return 0, ErrUnavailable
	}
	window := c.MaxWindow
	if window == nil {
		window = c.Window
	}
	if window == nil || *window > int64(^uint(0)>>1) {
		return 0, ErrUnavailable
	}
	return *window, nil
}

func codexUsableContext(window int64) (int64, string, error) {
	if window < 2 || window > 1<<31 {
		return 0, "", ErrUnavailable
	}
	// One eighth scales down for small models; the ceiling retains established
	// 16k headroom for large models without consuming an unbounded input share.
	reserve := min((window+7)/8, int64(16000))
	return window - reserve, "system_window_eighth_capped_16000", nil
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
	measured, err := measureCodexCapacity(r, wire, model)
	if err != nil {
		return measured, err
	}
	policy, policyErr := contextPagingPolicyFromObservation(model, measured)
	if policyErr == nil && measured.EstimatedInputTokens >= policy.HighWater {
		return measured, ErrContextCapacity
	}
	return measured, nil
}
