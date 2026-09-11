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
	client   *http.Client // private full-chain HTTP fixture; never operator configuration
}

func (e codexExchange) exchange(ctx context.Context, code, verifier, redirect string) (verifiedGrant, error) {
	var empty verifiedGrant
	var err error
	e, err = e.withSigningKeys(ctx)
	if err != nil {
		return empty, err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {CodexProfile().ClientID}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {redirect}}
	raw, err := e.tokenRequest(ctx, form.Encode(), "application/x-www-form-urlencoded")
	if err != nil {
		return empty, err
	}
	defer clear(raw)
	return e.grant(raw, time.Now())
}

func (e codexExchange) tokenRequest(ctx context.Context, body, contentType string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, strings.NewReader(body))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.GetBody = nil
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 8192}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return ErrUnavailable }}
	if e.client != nil {
		client = e.client
	}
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
	wire, err := decodeCodexTokens(raw)
	if err != nil {
		return empty, ErrUnavailable
	}
	if wire.Refresh == nil || wire.ID == nil {
		return empty, ErrUnavailable
	}
	identity, err := verifyCodexIdentity(*wire.ID, e.keys)
	if err != nil {
		return empty, ErrUnavailable
	}
	return codexTokenGrant(wire, *wire.Refresh, identity, now)
}

func codexTokenGrant(wire codexTokenResponse, refresh string, identity codexIdentity, now time.Time) (verifiedGrant, error) {
	var expiry *int64
	if wire.Expires != nil {
		v := now.Unix() + *wire.Expires
		expiry = &v
	}
	payload, err := json.Marshal(codexGrantPayload{wire.Access, refresh, expiry, now.Unix(), identity.subject, identity.workspace})
	if err != nil || len(payload) > 16384 {
		clear(payload)
		return verifiedGrant{}, ErrUnavailable
	}
	return verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: identity.subject, workspace: identity.workspace, name: identity.name, payload: &CredentialInput{value: payload}}, nil
}
