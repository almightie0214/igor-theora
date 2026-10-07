package codex

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"time"
)

// PKCEConfig contains the provider's registered OAuth settings.
type PKCEConfig struct {
	Provider, AuthorizeURL, TokenURL, ClientID, Scope string
	Listen, CallbackPath, SuccessURL                  string
	Extra                                             url.Values
	JSONExchange                                      bool
}

func CodexLoginConfig() PKCEConfig {
	return PKCEConfig{Provider: "codex", AuthorizeURL: defaultAuthorizeURL, TokenURL: defaultTokenURL,
		ClientID: oauthClientID, Scope: "openid profile email offline_access api.connectors.read api.connectors.invoke",
		Listen: "127.0.0.1:1455", CallbackPath: "/auth/callback",
		Extra: url.Values{"id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}, "originator": {"codex_cli_rs"}}}
}

func ClaudeLoginConfig() PKCEConfig {
	return PKCEConfig{Provider: "claude", AuthorizeURL: "https://claude.com/cai/oauth/authorize",
		TokenURL: "https://platform.claude.com/v1/oauth/token", ClientID: "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
		Scope:  "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload",
		Listen: "127.0.0.1:0", CallbackPath: "/callback", JSONExchange: true,
		SuccessURL: "https://platform.claude.com/oauth/code/success?app=claude-code", Extra: url.Values{"code": {"true"}}}
}

func loginExchange(config PKCEConfig, code, redirect, verifier, state string) (string, io.Reader) {
	fields := map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirect, "client_id": config.ClientID, "code_verifier": verifier}
	if config.JSONExchange {
		fields["state"] = state
		data, _ := json.Marshal(fields)
		return "application/json", strings.NewReader(string(data))
	}
	form := url.Values{}
	for key, value := range fields {
		form.Set(key, value)
	}
	return "application/x-www-form-urlencoded", strings.NewReader(form.Encode())
}

func loginAuth(ctx context.Context, opts LoginOptions, token tokenResponse) (*Auth, error) {
	if token.RefreshToken == "" {
		return nil, &ErrProviderRejected{Body: "token response has no refresh token"}
	}
	account := token.Account.UUID
	if opts.Config.Provider == "codex" {
		jwt := token.IDToken
		if jwt == "" {
			jwt = token.AccessToken
		}
		var err error
		account, err = AccountIDFromJWT(jwt)
		if err != nil {
			return nil, err
		}
	}
	ua := CLIUserAgent(opts.Config.Provider, "")
	if ua != "" {
		version, err := LatestCLIVersion(ctx, opts.Config.Provider, opts.ReleaseBaseURL)
		if err == nil && higherCLIVersion(version, userAgentVersion(opts.Config.Provider, ua)) {
			ua = CLIUserAgent(opts.Config.Provider, version)
		}
	}
	email := token.Account.Email
	if opts.Config.Provider == "codex" || opts.Config.Provider == "xai" {
		email, _ = EmailFromJWT(token.IDToken)
	}
	auth := &Auth{Provider: opts.Config.Provider, AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: token.IDToken, AccountID: account, Email: email, UserAgent: ua,
		ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second), path: opts.Path}
	return persistLogin(ctx, auth)
}

func persistLogin(ctx context.Context, auth *Auth) (*Auth, error) {
	if err := authAbsent(auth.path); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := saveAuth(auth); err != nil {
		return nil, err
	}
	return auth, nil
}
