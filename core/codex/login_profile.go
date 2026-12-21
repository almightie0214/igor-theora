package codex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Each subscription owns its authorization and refresh endpoints and its client version.
type subscription struct {
	AuthorizeURL, TokenURL, ClientID, Scope string
	Listen, CallbackPath, SuccessURL        string
	Extra                                   url.Values
	version                                 *versionSource
}

var subscriptions = map[string]subscription{
	"codex": {
		AuthorizeURL: "https://auth.openai.com/oauth/authorize", TokenURL: "https://auth.openai.com/oauth/token",
		ClientID: "app_EMoamEEZ73f0CkXaXp7hrann", Scope: "openid profile email offline_access api.connectors.read api.connectors.invoke",
		Listen: "127.0.0.1:1455", CallbackPath: "/auth/callback",
		Extra:   url.Values{"id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}, "originator": {"codex_cli_rs"}},
		version: &versionSource{url: "https://registry.npmjs.org/@openai/codex/latest", decode: npmVersion},
	},
	"claude": {
		AuthorizeURL: "https://claude.com/cai/oauth/authorize", TokenURL: "https://platform.claude.com/v1/oauth/token",
		ClientID: "9d1c250a-e61b-44d9-88ed-5944d1962f5e", Scope: "user:profile user:inference",
		Listen: "127.0.0.1:0", CallbackPath: "/callback", Extra: url.Values{"code": {"true"}},
		SuccessURL: "https://platform.claude.com/oauth/code/success?app=claude-code",
		version:    &versionSource{url: "https://api.github.com/repos/anthropics/claude-code/releases/latest", decode: githubVersion},
	},
}

func IsSubscription(id string) bool {
	_, ok := subscriptions[id]
	return ok
}

func exchangeCode(ctx context.Context, client *http.Client, provider, code, redirect, verifier, state string) (*Auth, error) {
	config := subscriptions[provider]
	fields := map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirect, "client_id": config.ClientID, "code_verifier": verifier}
	var body io.Reader
	contentType, agent := "application/x-www-form-urlencoded", ""
	if provider == "claude" {
		version, err := config.version.load(ctx, client, false)
		if err != nil {
			return nil, err
		}
		fields["state"] = state
		data, _ := json.Marshal(fields)
		body, contentType, agent = bytes.NewReader(data), "application/json", claudeUserAgent(version)
	} else {
		form := url.Values{}
		for key, value := range fields {
			form.Set(key, value)
		}
		body = strings.NewReader(form.Encode())
	}
	token, err := exchangeTokens(ctx, client, config.TokenURL, contentType, body, agent, 0)
	if err != nil {
		return nil, err
	}
	return loginAuth(provider, token)
}

func loginAuth(provider string, token tokenResponse) (*Auth, error) {
	if token.RefreshToken == "" {
		return nil, &ErrProviderRejected{Body: "token response has no refresh token"}
	}
	account, email := token.Account.UUID, token.Account.Email
	if provider == "codex" {
		var claims struct {
			Auth struct {
				AccountID string `json:"chatgpt_account_id"`
			} `json:"https://api.openai.com/auth"`
		}
		if err := jwtClaims(cmp.Or(token.IDToken, token.AccessToken), &claims); err != nil {
			return nil, err
		}
		account, email = claims.Auth.AccountID, emailFromJWT(token.IDToken)
	}
	if account == "" {
		return nil, ErrAccountIDMissing
	}
	return &Auth{Provider: provider, AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: token.IDToken, AccountID: account, Email: email,
		ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)}, nil
}
