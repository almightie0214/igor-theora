package studio

import (
	"encoding/json"
	"strings"
)

type codexGrantPayload struct {
	Access      string `json:"access_token"`
	Refresh     string `json:"refresh_token"`
	Expiry      *int64 `json:"access_expires_at"`
	RefreshedAt int64  `json:"refreshed_at"`
	Subject     string `json:"verified_subject"`
	Workspace   string `json:"verified_workspace"`
}

type codexTokenResponse struct {
	Access  string          `json:"access_token"`
	Refresh *string         `json:"refresh_token"`
	ID      *string         `json:"id_token"`
	Type    json.RawMessage `json:"token_type"`
	Expires *int64          `json:"expires_in"`
}

func validCodexToken(value string) bool {
	return value != "" && len(value) <= 16384 && !strings.ContainsAny(value, " \t\r\n\x00")
}

// The official client always sends Bearer; its response decoder has no type
// field. Omission is supported, while an explicit contradictory type is rejected.
func decodeCodexTokens(raw []byte) (codexTokenResponse, error) {
	var wire codexTokenResponse
	if strictOAuthJSON(raw, &wire) != nil || !validCodexToken(wire.Access) {
		return wire, ErrUnavailable
	}
	for _, token := range []*string{wire.Refresh, wire.ID} {
		if token != nil && !validCodexToken(*token) {
			return wire, ErrUnavailable
		}
	}
	if len(wire.Type) != 0 {
		var value string
		if json.Unmarshal(wire.Type, &value) != nil || !strings.EqualFold(value, "Bearer") {
			return wire, ErrUnavailable
		}
	}
	if wire.Expires != nil && (*wire.Expires <= 0 || *wire.Expires > 31536000) {
		return wire, ErrUnavailable
	}
	return wire, nil
}
