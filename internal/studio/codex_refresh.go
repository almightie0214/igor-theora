package studio

import (
	"context"
	"encoding/json"
	"net/url"
	"time"
)

// refresh uses the acquisition transport bounds and never retries. Rotation
// omission semantics remain unverified in the pinned profile: missing, null and
// empty are each rejected, not silently replaced with the consumed old token.
func (e codexExchange) refresh(ctx context.Context, payload []byte) (verifiedGrant, error) {
	var old struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expiry  *int64 `json:"access_expires_at"`
	}
	if strictOAuthJSON(payload, &old) != nil || old.Refresh == "" {
		return verifiedGrant{}, ErrUnavailable
	}
	var err error
	e, err = e.withSigningKeys(ctx)
	if err != nil {
		return verifiedGrant{}, err
	}
	raw, err := e.tokenRequest(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {CodexProfile().ClientID}, "refresh_token": {old.Refresh}})
	if err != nil {
		return verifiedGrant{}, err
	}
	defer clear(raw)
	return e.refreshResponse(raw, time.Now())
}

func (e codexExchange) refreshResponse(raw []byte, now time.Time) (verifiedGrant, error) {
	var fields map[string]json.RawMessage
	if strictOAuthJSON(raw, &fields) != nil {
		return verifiedGrant{}, ErrUnavailable
	}
	token, ok := fields["refresh_token"]
	if !ok {
		return verifiedGrant{}, ErrUnavailable
	}
	if string(token) == "null" {
		return verifiedGrant{}, ErrUnavailable
	}
	var value string
	if json.Unmarshal(token, &value) != nil || value == "" {
		return verifiedGrant{}, ErrUnavailable
	}
	// A returned ID token must pass the same trusted signature/principal verifier.
	// Missing identity is unavailable until a provider-specific contract is pinned.
	return e.grant(raw, now)
}
