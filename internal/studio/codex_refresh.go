package studio

import (
	"context"
	"encoding/json"
	"time"
)

// Refresh is one JSON POST after the durable claim and fixed metadata lookup.
// Missing/null optional tokens follow official persist_tokens. Empty values and
// missing access are rejected: an unchanged access token is not proven fresh.
func (e codexExchange) refresh(ctx context.Context, payload []byte) (verifiedGrant, error) {
	var old codexGrantPayload
	if strictOAuthJSON(payload, &old) != nil || !validCodexToken(old.Refresh) {
		return verifiedGrant{}, ErrUnavailable
	}
	var err error
	e, err = e.withSigningKeys(ctx)
	if err != nil {
		return verifiedGrant{}, err
	}
	body, _ := json.Marshal(map[string]string{"grant_type": "refresh_token", "client_id": CodexProfile().ClientID, "refresh_token": old.Refresh})
	defer clear(body)
	raw, err := e.tokenRequest(ctx, string(body), "application/json")
	if err != nil {
		return verifiedGrant{}, err
	}
	defer clear(raw)
	wire, err := decodeCodexTokens(raw)
	if err != nil {
		return verifiedGrant{}, err
	}
	identity := codexIdentity{subject: old.Subject, workspace: old.Workspace}
	if wire.ID != nil {
		identity, err = verifyCodexIdentity(*wire.ID, e.keys)
		if err != nil {
			return verifiedGrant{}, err
		}
	}
	// Stored identity came from verified acquisition, never unverified JWT decode.
	// commitRefresh independently compares it to the claimed DB principal.
	if !validKey(identity.subject) || !validKey(identity.workspace) {
		return verifiedGrant{}, ErrUnavailable
	}
	if wire.Refresh != nil {
		old.Refresh = *wire.Refresh
	}
	return codexTokenGrant(wire, old.Refresh, identity, time.Now())
}
