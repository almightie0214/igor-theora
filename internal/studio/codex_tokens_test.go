package studio

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"
)

func TestCodexTokenResponseContract(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
		valid bool
	}{
		{"token_type", "Bearer", true}, {"token_type", nil, false}, {"token_type", "", false}, {"token_type", "MAC", false},
		{"expires_in", nil, true}, {"expires_in", 3600, true}, {"expires_in", 0, false}, {"expires_in", "3600", false},
		{"access_token", nil, false}, {"access_token", "", false}, {"refresh_token", nil, true}, {"refresh_token", "", false},
		{"id_token", nil, true}, {"id_token", "", false},
	} {
		raw, _ := json.Marshal(map[string]any{"access_token": "access", tc.field: tc.value})
		_, err := decodeCodexTokens(raw)
		if (err == nil) != tc.valid {
			t.Fatalf("%s %v: %v", tc.field, tc.value, err)
		}
	}
	for _, raw := range []string{`{"refresh_token":"r"}`, `{"access_token":"a","access_token":"b"}`, `{"ACCESS_TOKEN":"a"}`, `null`} {
		if _, err := decodeCodexTokens([]byte(raw)); err == nil {
			t.Fatal("ambiguous/missing access accepted")
		}
	}
}

func TestCodexCodeResponseWithoutTypeOrExpiry(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wire := codexExchange{keys: map[string]*rsa.PublicKey{"fixture": &key.PublicKey}}
	raw, _ := json.Marshal(map[string]string{"access_token": "access", "refresh_token": "refresh", "id_token": signedCodexFixture(t, key, codexClaims("s"))})
	g, err := wire.grant(raw, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer clear(g.payload.value)
	var payload codexGrantPayload
	if json.Unmarshal(g.payload.value, &payload) != nil || payload.Expiry != nil || payload.Subject != "s" || payload.Workspace != "workspace" {
		t.Fatal("grant provenance/unknown expiry")
	}
}
