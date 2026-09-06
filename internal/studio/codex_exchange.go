package studio

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// codexExchange is private: fixture transport and trusted keys cannot be supplied
// through the operator API. No discovery URL is followed and no retries occur.
type codexExchange struct {
	endpoint string
	keys     map[string]*rsa.PublicKey
}

func (e codexExchange) exchange(ctx context.Context, code, verifier, redirect string) (verifiedGrant, error) {
	var empty verifiedGrant
	var err error
	e, err = e.withSigningKeys(ctx)
	if err != nil {
		return empty, err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {CodexProfile().ClientID}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirect}}
	raw, err := e.tokenRequest(ctx, form)
	if err != nil {
		return empty, err
	}
	defer clear(raw)
	return e.grant(raw, time.Now())
}

func (e codexExchange) tokenRequest(ctx context.Context, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 8192}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return ErrUnavailable }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32769))

	if err != nil || len(raw) > 32768 || resp.StatusCode != http.StatusOK {
		clear(raw)
		return nil, ErrUnavailable
	}
	return raw, nil
}

func (e codexExchange) grant(raw []byte, now time.Time) (verifiedGrant, error) {
	var empty verifiedGrant
	var wire struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		ID      string `json:"id_token"`
		Type    string `json:"token_type"`
		Expires *int64 `json:"expires_in"`
	}
	if strictOAuthJSON(raw, &wire) != nil {
		return empty, ErrUnavailable
	}
	if wire.Access == "" || wire.Refresh == "" || !strings.EqualFold(wire.Type, "Bearer") {
		return empty, ErrUnavailable
	}
	identity, err := verifyCodexIdentity(wire.ID, e.keys)
	if err != nil {
		return empty, ErrUnavailable
	}
	// A missing access lifetime stays unknown; ID-token exp is not substituted.
	var expiry *int64
	if wire.Expires != nil {
		if *wire.Expires <= 0 || *wire.Expires > 31536000 {
			return empty, ErrUnavailable
		}
		v := now.Unix() + *wire.Expires
		expiry = &v
	}
	payload, err := json.Marshal(struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expiry  *int64 `json:"access_expires_at"`
	}{wire.Access, wire.Refresh, expiry})
	if err != nil || len(payload) > 16384 {
		clear(payload)
		return empty, ErrUnavailable
	}
	return verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: identity.subject, workspace: identity.workspace, payload: &CredentialInput{value: payload}}, nil
}
