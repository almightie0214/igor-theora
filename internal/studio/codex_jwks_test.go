package studio

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func codexJWKFixture(key *rsa.PublicKey) map[string]any {
	return map[string]any{"kty": "RSA", "kid": "fixture", "use": "sig", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}
}

func codexJWKSFixture(items ...map[string]any) []byte {
	raw, _ := json.Marshal(map[string]any{"keys": items})
	return raw
}

const codexDiscoveryFixture = `{"issuer":"https://auth.openai.com","jwks_uri":"https://auth.openai.com/.well-known/jwks.json","id_token_signing_alg_values_supported":["RS256"]}`

func TestCodexSigningKeysVerifyIdentity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := decodeCodexSigningKeys(codexJWKSFixture(codexJWKFixture(&key.PublicKey)))
	if err != nil {
		t.Fatal(err)
	}
	claims := codexClaims("test-subject")
	token := signedCodexFixture(t, key, claims)
	identity, err := verifyCodexIdentity(token, keys)
	if err != nil || identity.subject != "test-subject" || identity.workspace != "workspace" {
		t.Fatal("loaded key did not verify identity", err)
	}
	delete(keys, "fixture")
	if _, err = verifyCodexIdentity(token, keys); err == nil {
		t.Fatal("unknown kid accepted")
	}
}

func TestCodexSigningKeysRejectAmbiguity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"kty", "kid", "use", "alg", "n", "e"} {
		t.Run(field, func(t *testing.T) {
			item := codexJWKFixture(&key.PublicKey)
			item[field] = ""
			if _, err := decodeCodexSigningKeys(codexJWKSFixture(item)); err == nil {
				t.Fatal("missing required key field")
			}
		})
	}
	item := codexJWKFixture(&key.PublicKey)
	raw := codexJWKSFixture(item)
	cases := [][]byte{
		[]byte(`{"keys":[]}`), []byte(`{"keys":null}`), []byte(`{"keys":{},"keys":[]}`),
		codexJWKSFixture(item, item), []byte(strings.Replace(string(raw), `"kid":"fixture"`, `"kid":"fixture","kid":"other"`, 1)),
		[]byte(strings.Replace(string(raw), `"keys"`, `"KEYS"`, 1)), append(raw, []byte(` {}`)...),
		[]byte(strings.Repeat(" ", maxCodexJWKSBytes+1)),
	}
	for i, raw := range cases {
		if _, err := decodeCodexSigningKeys(raw); err == nil {
			t.Fatalf("ambiguous document %d accepted", i)
		}
	}
}

func TestCodexSigningKeyIntegerBounds(t *testing.T) {
	n := new(big.Int).Lsh(big.NewInt(1), 2047)
	n.Add(n, big.NewInt(1))
	valid := codexJWKFixture(&rsa.PublicKey{N: n, E: 65537})
	for _, tc := range []struct{ field, value string }{
		{"n", base64.RawURLEncoding.EncodeToString([]byte{1})},
		{"n", base64.RawURLEncoding.EncodeToString(append([]byte{0}, n.Bytes()...))},
		{"n", base64.RawURLEncoding.EncodeToString(make([]byte, 1025))},
		{"n", base64.RawURLEncoding.EncodeToString(new(big.Int).Sub(n, big.NewInt(1)).Bytes())},
		{"e", "Ag"}, {"e", "AQ"}, {"e", "gAAAAQ"}, {"e", "AQAB="}, {"e", "AAEAAQ"}, {"e", "Ax"},
	} {
		item := map[string]any{}
		for k, v := range valid {
			item[k] = v
		}
		item[tc.field] = tc.value
		if _, err := decodeCodexSigningKeys(codexJWKSFixture(item)); err == nil {
			t.Fatalf("invalid %s=%s", tc.field, tc.value)
		}
	}
}

type codexKeysRoundTrip func(*http.Request) (*http.Response, error)

func (f codexKeysRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type codexKeysBody struct {
	io.Reader
	closed bool
}

func (b *codexKeysBody) Close() error { b.closed = true; return nil }

func TestCodexSigningKeysTransport(t *testing.T) {
	for _, mode := range []string{"success", "status", "oversized", "redirect", "cancelled"} {
		for _, endpoint := range []string{codexDiscoveryURL, codexJWKSURL} {
			t.Run(mode+endpoint, func(t *testing.T) { checkCodexKeyTransport(t, mode, endpoint) })
		}
	}
}

func checkCodexKeyTransport(t *testing.T, mode, endpoint string) {
	t.Helper()
	key := &rsa.PublicKey{N: new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 2047), big.NewInt(1)), E: 65537}
	body := &codexKeysBody{Reader: strings.NewReader(string(codexJWKSFixture(codexJWKFixture(key))))}
	discoveryBody := &codexKeysBody{Reader: strings.NewReader(codexDiscoveryFixture)}
	client := codexIdentityHTTPClient()
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil || !transport.DisableKeepAlives || client.Timeout != 15*time.Second || transport.MaxResponseHeaderBytes != 8192 {
		t.Fatal("unsafe client settings")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	client.Transport = codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || len(r.Header) != 0 || r.Body != nil {
			t.Fatal("untrusted destination or credential attached")
		}
		selected := body
		if calls == 1 && r.URL.String() == codexDiscoveryURL {
			selected = discoveryBody
		} else if calls != 2 || r.URL.String() != codexJWKSURL {
			t.Fatal("unexpected destination or request order")
		}
		status := http.StatusOK
		header := make(http.Header)
		fault := ""
		if r.URL.String() == endpoint {
			fault = mode
		}
		switch fault {
		case "status":
			status = http.StatusServiceUnavailable
		case "oversized":
			selected.Reader = strings.NewReader(strings.Repeat("x", maxCodexJWKSBytes+1))
		case "redirect":
			status = http.StatusTemporaryRedirect
			header.Set("Location", "https://untrusted.invalid/keys")
		case "cancelled":
			cancel()
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: status, Header: header, Body: selected, Request: r}, nil
	})
	keys, err := fetchCodexSigningKeys(ctx, client)
	if (err == nil) != (mode == "success") || (mode == "success" && len(keys) != 1) {
		t.Fatal("unexpected transport result", err)
	}
	wantCalls := 2
	if endpoint == codexDiscoveryURL && mode != "success" {
		wantCalls = 1
	}
	if calls != wantCalls || (mode != "cancelled" && (!discoveryBody.closed || (calls == 2 && !body.closed))) {
		t.Fatal("retry, redirect or body leak")
	}
}

func TestCodexDiscoveryDoesNotWidenAuthority(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(codexDiscoveryFixture, `"issuer":"https://auth.openai.com"`, `"issuer":"https://untrusted.invalid"`, 1),
		strings.Replace(codexDiscoveryFixture, codexJWKSURL, "https://auth.openai.com/unreviewed-keys", 1),
		strings.Replace(codexDiscoveryFixture, codexJWKSURL, "https://untrusted.invalid/keys", 1),
		strings.Replace(codexDiscoveryFixture, `"RS256"`, `"HS256"`, 1),
		strings.Replace(codexDiscoveryFixture, `"issuer":`, `"issuer":"https://auth.openai.com","issuer":`, 1),
	} {
		calls := 0
		client := codexIdentityHTTPClient()
		client.Transport = codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw)), Request: r}, nil
		})
		if _, err := fetchCodexSigningKeys(context.Background(), client); err == nil || calls != 1 {
			t.Fatal("discovery widened destination or algorithm authority", err)
		}
	}
}

func TestCodexSigningKeysBeforeTokenConsumption(t *testing.T) {
	e := codexExchange{endpoint: "https://untrusted.invalid/token"}
	if _, err := e.exchange(context.Background(), "code", "verifier", "redirect"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("untrusted endpoint reached", err)
	}
	if _, err := e.refresh(context.Background(), []byte(`{"refresh_token":"fixture"}`)); !errors.Is(err, ErrUnavailable) {
		t.Fatal("untrusted refresh reached", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.endpoint = CodexProfile().Token
	if _, err := e.withSigningKeys(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("cancelled key fetch accepted", err)
	}
}

// Explicitly opt-in public metadata probe. It never logs in, exchanges tokens or
// invokes a model. A skipped probe is not live OAuth acceptance.
func TestCodexPublicSigningKeys(t *testing.T) {
	if os.Getenv("THEORA_TEST_PUBLIC_OIDC") != "1" {
		t.Skip("public metadata probe not requested")
	}
	e, err := (codexExchange{endpoint: CodexProfile().Token}).withSigningKeys(context.Background())
	if err != nil || len(e.keys) == 0 {
		t.Fatal("fixed public key source unavailable", err)
	}
	t.Logf("%s: %d public signing keys; no OAuth or inference", CodexIdentityEvidenceRevision, len(e.keys))
}
