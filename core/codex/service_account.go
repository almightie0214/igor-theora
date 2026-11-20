package codex

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const serviceTokenURL = "https://oauth2.googleapis.com/token"

type serviceAccount struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	ClientEmail  string `json:"client_email"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	key          *rsa.PrivateKey
}

func parseServiceAccount(raw []byte) (serviceAccount, error) {
	var sa serviceAccount
	if len(raw) > 16<<10 || json.Unmarshal(raw, &sa) != nil || sa.Type != "service_account" ||
		strings.TrimSpace(sa.ProjectID) == "" || strings.TrimSpace(sa.ClientEmail) == "" || sa.PrivateKey == "" {
		return sa, ErrAuthFileInvalid
	}
	block, rest := pem.Decode([]byte(sa.PrivateKey))
	if block == nil || block.Type != "PRIVATE KEY" || len(strings.TrimSpace(string(rest))) != 0 {
		return sa, ErrAuthFileInvalid
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return sa, ErrAuthFileInvalid
	}
	sa.key, _ = key.(*rsa.PrivateKey)
	if sa.key == nil {
		return sa, ErrAuthFileInvalid
	}
	return sa, nil
}

func (a *Auth) validateServiceAccount(provider Provider) error {
	if !provider.ServiceAccount || a.APIKey != "" || a.AccessToken != "" || a.RefreshToken != "" {
		return ErrAuthFileInvalid
	}
	_, err := parseServiceAccount(a.ServiceAccount)
	return err
}

// ValidateServiceAccount shares the file parser with the console key boundary.
func ValidateServiceAccount(raw []byte) error {
	_, err := parseServiceAccount(raw)
	return err
}

func (v authValues) key() bool { return v.apiKey != "" || len(v.serviceAccount) > 0 }

// KeyIdentity is independent of formatting and derived access tokens.
func (a *Auth) KeyIdentity() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ServiceAccount) > 0 {
		sa, _ := parseServiceAccount(a.ServiceAccount)
		return sa.ClientEmail + "\x00" + sa.PrivateKeyID
	}
	return a.APIKey + "\x00" + a.WorkspaceID
}

// Called only while mu is held; tokenMu is deliberately independent of mu.
func (a *Auth) secrets() []string {
	secrets := []string{a.AccessToken, a.RefreshToken, a.IDToken, a.APIKey, string(a.ServiceAccount)}
	if len(a.ServiceAccount) > 0 {
		sa, _ := parseServiceAccount(a.ServiceAccount)
		secrets = append(secrets, sa.PrivateKey)
	}
	return secrets
}

func (a *Auth) bearer(ctx context.Context, client *Client, sent authValues, stale string) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	revision := sent.revision()
	now := client.opts.Now()
	if a.tokenFor == revision && now.Add(60*time.Second).Before(a.tokenUntil) && a.token != stale {
		return a.token, nil
	}
	sa, err := parseServiceAccount(sent.serviceAccount)
	if err != nil {
		return "", authRejection(&ErrProviderRejected{Body: "invalid service account"}, sent)
	}
	assertion, err := sa.assertion(now)
	if err != nil {
		return "", errors.New("sign service account assertion failed")
	}
	endpoint := client.opts.TokenURL
	if endpoint == "" {
		endpoint = serviceTokenURL
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	token, err := postToken(ctx, client.http, endpoint, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), nil, 3600)
	if err != nil {
		return "", serviceTokenError(err, sent)
	}
	a.token, a.tokenFor = token.AccessToken, revision
	a.tokenUntil = now.Add(time.Duration(token.ExpiresIn) * time.Second)
	return a.token, nil
}

func (sa serviceAccount) assertion(now time.Time) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"iss": sa.ClientEmail, "scope": "https://www.googleapis.com/auth/cloud-platform", "aud": serviceTokenURL, "iat": now.Unix(), "exp": now.Unix() + 3600})
	payload := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	hash := sha256.Sum256([]byte(payload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, sa.key, crypto.SHA256, hash[:])
	return payload + "." + base64.RawURLEncoding.EncodeToString(signature), err
}

func serviceTokenError(err error, sent authValues) error {
	var refused *tokenRefused
	var invalid *tokenInvalid
	if errors.As(err, &invalid) || (errors.As(err, &refused) && refused.Status != 429 && refused.Status < 500) {
		status := 0
		if refused != nil {
			status = refused.Status
		}
		if invalid != nil {
			status = invalid.Status
		}
		return &ErrProviderRejected{Status: status, Body: "service account token exchange rejected", AuthRevision: sent.revision()}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("service account token exchange: %w", ErrProviderUnavailable)
}

// Both model POST and query GET keep URL, bearer, redaction and rejection on one snapshot.
func (c *Client) authorized(ctx context.Context, req *http.Request, sent *authValues) (*http.Response, error) {
	if len(sent.serviceAccount) == 0 {
		sent.setHeaders(req.Header)
		return c.http.Do(req)
	}
	stale := ""
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.auth.bearer(ctx, c, *sent, stale)
		if err != nil {
			return nil, err
		}
		sent.secrets = append(sent.secrets, token)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := c.http.Do(req)
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			return resp, err
		}
		resp.Body.Close()
		stale = token
		if attempt == 0 && req.GetBody != nil {
			req.Body, err = req.GetBody()
			if err != nil {
				return nil, err
			}
		}
	}
	return nil, &ErrProviderRejected{Status: 401, Body: "vertex API key rejected", AuthRevision: sent.revision()}
}

func (v authValues) endpoint(endpoint, model string) string {
	if len(v.serviceAccount) > 0 {
		sa, _ := parseServiceAccount(v.serviceAccount)
		endpoint = strings.ReplaceAll(endpoint, "{project}", url.PathEscape(sa.ProjectID))
	}
	return strings.ReplaceAll(endpoint, "{model}", url.PathEscape(model))
}
