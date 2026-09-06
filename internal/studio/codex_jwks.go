package studio

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"io"
	"math/big"
	"net/http"
	"slices"
	"time"
)

// Identity evidence is versioned separately from the persisted invocation wire
// protocol. See docs/studio-codex-identity-source.md; v1 receipts are not rewritten.
const CodexIdentityEvidenceRevision = "codex-identity-source-2026-09-07-v1"

const codexJWKSURL = "https://auth.openai.com/.well-known/jwks.json"
const codexDiscoveryURL = "https://auth.openai.com/.well-known/openid-configuration"
const maxCodexJWKSBytes = 64 << 10

// withSigningKeys resolves keys before consuming a code or refresh token. Keys
// supplied by package-private fixtures never cause public network access.
// No cache, discovery redirect, unknown-kid retry or token replay is implied.
func (e codexExchange) withSigningKeys(ctx context.Context) (codexExchange, error) {
	if e.keys != nil {
		return e, nil
	}
	if e.endpoint != CodexProfile().Token {
		return e, ErrUnavailable
	}
	client := codexIdentityHTTPClient()
	defer client.CloseIdleConnections()
	if e.client != nil {
		client = e.client
	}
	keys, err := fetchCodexSigningKeys(ctx, client)
	if err != nil {
		return e, err
	}
	e.keys = keys
	return e, nil
}

func codexIdentityHTTPClient() *http.Client {
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 5 * time.Second, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 8192}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return ErrUnavailable }}
}

// The client seam is private for deterministic transport tests; the destination
// never comes from a JWT, discovery response, operator setting or model input.
func fetchCodexSigningKeys(ctx context.Context, client *http.Client) (map[string]*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := readCodexIdentityDocument(ctx, client, codexDiscoveryURL)
	if err != nil {
		return nil, err
	}
	var discovery struct {
		Issuer     string   `json:"issuer"`
		JWKS       string   `json:"jwks_uri"`
		Algorithms []string `json:"id_token_signing_alg_values_supported"`
	}
	if strictOAuthJSON(raw, &discovery) != nil || discovery.Issuer != CodexProfile().Issuer || discovery.JWKS != codexJWKSURL {
		return nil, ErrUnavailable
	}
	if !slices.Contains(discovery.Algorithms, "RS256") {
		return nil, ErrUnavailable
	}
	raw, err = readCodexIdentityDocument(ctx, client, codexJWKSURL)
	if err != nil {
		return nil, err
	}
	return decodeCodexSigningKeys(raw)
}

func readCodexIdentityDocument(ctx context.Context, client *http.Client, endpoint string) ([]byte, error) {
	if endpoint != codexDiscoveryURL && endpoint != codexJWKSURL {
		return nil, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCodexJWKSBytes+1))
	if err != nil || len(raw) > maxCodexJWKSBytes {
		return nil, ErrUnavailable
	}
	return raw, nil
}

type codexSigningKey struct {
	Kty, Kid, Use, Alg string
	N, E               string
}

func decodeCodexSigningKeys(raw []byte) (map[string]*rsa.PublicKey, error) {
	var wire struct {
		Keys []codexSigningKey `json:"keys"`
	}
	if len(raw) > maxCodexJWKSBytes || strictOAuthJSON(raw, &wire) != nil {
		return nil, ErrUnavailable
	}
	if len(wire.Keys) == 0 || len(wire.Keys) > 32 {
		return nil, ErrUnavailable
	}
	keys := make(map[string]*rsa.PublicKey, len(wire.Keys))
	for _, item := range wire.Keys {
		if !validKey(item.Kid) || keys[item.Kid] != nil {
			return nil, ErrUnavailable
		}
		key, err := item.publicKey()
		if err != nil {
			return nil, err
		}
		keys[item.Kid] = key
	}
	return keys, nil
}

func (k codexSigningKey) publicKey() (*rsa.PublicKey, error) {
	if k.Kty != "RSA" || k.Use != "sig" || k.Alg != "RS256" {
		return nil, ErrUnavailable
	}
	n, err := codexKeyInteger(k.N, 1024)
	if err != nil || n.BitLen() < 2048 || n.Bit(0) == 0 {
		return nil, ErrUnavailable
	}
	e, err := codexKeyInteger(k.E, 4)
	if err != nil || e.BitLen() > 31 || e.Int64() < 3 || e.Bit(0) == 0 {
		return nil, ErrUnavailable
	}
	return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
}

func codexKeyInteger(encoded string, maxBytes int) (*big.Int, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) == 0 || len(raw) > maxBytes {
		return nil, ErrUnavailable
	}
	if raw[0] == 0 || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		return nil, ErrUnavailable
	}
	return new(big.Int).SetBytes(raw), nil
}
