package studio

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func signedCodexFixture(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"fixture"}`))
	body := h + "." + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return body + "." + base64.RawURLEncoding.EncodeToString(sig)
}
func codexClaims(subject string) map[string]any {
	return map[string]any{"iss": CodexProfile().Issuer, "aud": CodexProfile().ClientID, "sub": subject, "exp": time.Now().Add(time.Hour).Unix(), "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "workspace"}}
}
func TestCodexIdentityAuthorizedParty(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]*rsa.PublicKey{"fixture": &key.PublicKey}
	cases := []struct {
		name    string
		present bool
		value   any
		valid   bool
	}{
		{"omitted", false, nil, true},
		{"client", true, CodexProfile().ClientID, true},
		{"empty", true, "", false},
		{"null", true, nil, false},
		{"other-client", true, "other", false},
		{"number", true, 1, false},
		{"boolean", true, true, false},
		{"array", true, []string{CodexProfile().ClientID}, false},
		{"object", true, map[string]any{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := codexClaims("subject")
			if tc.present {
				claims["azp"] = tc.value
			}
			_, err := verifyCodexIdentity(signedCodexFixture(t, key, claims), keys)
			if (err == nil) != tc.valid {
				t.Fatalf("azp validation: valid=%v, err=%v", tc.valid, err)
			}
		})
	}
}

func TestCodexIdentityValidation(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]*rsa.PublicKey{"fixture": &key.PublicKey}
	for _, field := range []string{"valid", "iss", "aud", "azp", "exp", "sub", "https://api.openai.com/auth", "multiple-aud"} {
		t.Run(field, func(t *testing.T) {
			c := codexClaims("subject")
			switch field {
			case "iss", "aud", "azp":
				c[field] = "wrong"
			case "exp":
				c[field] = time.Now().Unix()
			case "sub":
				c[field] = ""
			case "https://api.openai.com/auth":
				c[field] = map[string]any{"chatgpt_account_id": ""}
			case "multiple-aud":
				c["aud"] = []string{CodexProfile().ClientID, "other"}
			}
			_, err := verifyCodexIdentity(signedCodexFixture(t, key, c), keys)
			if (err == nil) != (field == "valid") {
				t.Fatal("identity validation", err)
			}
		})
	}
	c := codexClaims("subject")
	c["aud"] = []string{CodexProfile().ClientID, "other"}
	c["azp"] = CodexProfile().ClientID
	if _, err := verifyCodexIdentity(signedCodexFixture(t, key, c), keys); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyCodexIdentity(signedCodexFixture(t, key, c), nil); err == nil {
		t.Fatal("unknown key")
	}
	for _, raw := range []string{`{"sub":"a","sub":"b"}`, `{"a":{"b":1,"b":2}}`, `{} {}`} {
		var value any
		if strictOAuthJSON([]byte(raw), &value) == nil {
			t.Fatal("ambiguous JSON")
		}
	}
	wire, _ := json.Marshal(map[string]any{"access_token": "access", "refresh_token": "refresh", "token_type": "Bearer", "id_token": signedCodexFixture(t, key, c)})
	grant, err := (codexExchange{keys: keys}).grant(wire, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer clear(grant.payload.value)
	var payload map[string]any
	_ = json.Unmarshal(grant.payload.value, &payload)
	if payload["access_expires_at"] != nil {
		t.Fatal("ID expiry used as access expiry")
	}
}
