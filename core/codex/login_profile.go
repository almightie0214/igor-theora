package codex

import (
	"cmp"
	"io"
	"net/url"
	"strings"
	"time"
)

type PKCEConfig struct {
	AuthorizeURL, TokenURL, ClientID, Scope string
	Listen, CallbackPath                    string
	Extra                                   url.Values
}

func CodexLoginConfig() PKCEConfig {
	return PKCEConfig{AuthorizeURL: defaultAuthorizeURL, TokenURL: defaultTokenURL,
		ClientID: oauthClientID, Scope: "openid profile email offline_access api.connectors.read api.connectors.invoke",
		Listen: "127.0.0.1:1455", CallbackPath: "/auth/callback",
		Extra: url.Values{"id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}, "originator": {"codex_cli_rs"}}}
}

func loginExchange(config PKCEConfig, code, redirect, verifier string) (string, io.Reader) {
	fields := map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirect, "client_id": config.ClientID, "code_verifier": verifier}
	form := url.Values{}
	for key, value := range fields {
		form.Set(key, value)
	}
	return "application/x-www-form-urlencoded", strings.NewReader(form.Encode())
}

func loginAuth(token tokenResponse) (*Auth, error) {
	if token.RefreshToken == "" {
		return nil, &ErrProviderRejected{Body: "token response has no refresh token"}
	}
	jwt := cmp.Or(token.IDToken, token.AccessToken)
	var claims struct {
		Auth struct {
			AccountID string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if err := jwtClaims(jwt, &claims); err != nil {
		return nil, err
	}
	if claims.Auth.AccountID == "" {
		return nil, ErrAccountIDMissing
	}
	return &Auth{Provider: "codex", AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: token.IDToken, AccountID: claims.Auth.AccountID, Email: emailFromJWT(token.IDToken),
		ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)}, nil
}
