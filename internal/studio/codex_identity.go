package studio

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"
)

type codexIdentity struct{ subject, workspace, name string }

// strictOAuthJSON rejects duplicate members at every depth before typed decoding.
func strictOAuthJSON(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueOAuthValue(d, 0); err != nil {
		return ErrUnavailable
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrUnavailable
	}
	if json.Unmarshal(raw, out) != nil {
		return ErrUnavailable
	}
	return nil
}

func uniqueOAuthValue(d *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrUnavailable
	}
	token, err := d.Token()
	if err != nil {
		return ErrUnavailable
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return ErrUnavailable
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			if err != nil {
				return ErrUnavailable
			}
			name, ok := key.(string)
			if !ok || seen[name] || name != strings.ToLower(name) {
				return ErrUnavailable
			}
			seen[name] = true
		}
		if err := uniqueOAuthValue(d, depth+1); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

// Keys are trusted adapter input, never obtained from a JWT URL or caller profile.
// codex_jwks.go resolves the fixed issuer key source before token-consuming I/O.
func verifyCodexIdentity(token string, keys map[string]*rsa.PublicKey) (codexIdentity, error) {
	var empty codexIdentity
	if len(token) > 16384 {
		return empty, ErrUnavailable
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return empty, ErrUnavailable
	}
	header, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return empty, ErrUnavailable
	}
	var h struct {
		Alg  string          `json:"alg"`
		Kid  string          `json:"kid"`
		Crit json.RawMessage `json:"crit"`
	}
	if strictOAuthJSON(header, &h) != nil || h.Alg != "RS256" || len(h.Crit) != 0 {
		return empty, ErrUnavailable
	}
	key := keys[h.Kid]
	if key == nil || key.N.BitLen() < 2048 {
		return empty, ErrUnavailable
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return empty, ErrUnavailable
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig) != nil {
		return empty, ErrUnavailable
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return empty, ErrUnavailable
	}
	return parseCodexIdentity(raw, time.Now())
}

func parseCodexIdentity(raw []byte, now time.Time) (codexIdentity, error) {
	var c struct {
		Iss   string          `json:"iss"`
		Sub   string          `json:"sub"`
		Aud   json.RawMessage `json:"aud"`
		Azp   json.RawMessage `json:"azp"`
		Exp   int64           `json:"exp"`
		Email string          `json:"email"`
		Name  string          `json:"name"`
		Auth  struct {
			Workspace string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	var empty codexIdentity
	if strictOAuthJSON(raw, &c) != nil {
		return empty, ErrUnavailable
	}
	if c.Iss != CodexProfile().Issuer || c.Exp <= now.Unix() {
		return empty, ErrUnavailable
	}
	if !validKey(c.Sub) || !validKey(c.Auth.Workspace) {
		return empty, ErrUnavailable
	}
	if !codexAudience(c.Aud, c.Azp) {
		return empty, ErrUnavailable
	}
	name := c.Email
	if name == "" {
		name = c.Name
	}
	if name != "" && !validKey(name) {
		return empty, ErrUnavailable
	}
	return codexIdentity{c.Sub, c.Auth.Workspace, name}, nil
}

func codexAudience(raw json.RawMessage, authorizedParty json.RawMessage) bool {
	client := CodexProfile().ClientID
	var azp string
	// Only an omitted claim is optional; null and empty are not valid parties.
	if len(authorizedParty) != 0 {
		if json.Unmarshal(authorizedParty, &azp) != nil || azp != client {
			return false
		}
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == client
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil || len(many) == 0 {
		return false
	}
	if len(many) > 1 && azp != client {
		return false
	}
	seen := map[string]bool{}
	found := false
	for _, a := range many {
		if a == "" || seen[a] {
			return false
		}
		seen[a] = true
		found = found || a == client
	}
	return found
}
