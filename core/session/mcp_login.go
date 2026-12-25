package session

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

// savedLogin authorizes a token-less URL server with the console's login, if any.
// Logging in needs a person, so a 401 without a usable login only names what they must do.
type savedLogin struct{ login *config.MCPLogin }

func (h savedLogin) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	if h.login == nil {
		return nil, nil
	}
	return h.login.Source(ctx), nil
}

// Authorize answers 401. A nil error makes the SDK send the request once more with the token source's token.
func (h savedLogin) Authorize(ctx context.Context, req *http.Request, res *http.Response) error {
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		return nil
	}
	if h.login != nil {
		return h.login.Rejected(ctx, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	}
	return loginNeeded(ctx, req.URL, res)
}

// loginNeeded tells what a person can do about a 401. It looks for the metadata a login needs in the places the MCP
// authorization spec names.
func loginNeeded(ctx context.Context, endpoint *url.URL, res *http.Response) error {
	resource := endpoint.String()
	root := url.URL{Scheme: endpoint.Scheme, Host: endpoint.Host}
	type place struct{ metadata, resource string }
	var places []place
	challenges, _ := oauthex.ParseWWWAuthenticate(res.Header.Values("WWW-Authenticate"))
	for _, c := range challenges {
		if m := c.Params["resource_metadata"]; m != "" {
			places = append(places, place{m, resource})
		}
	}
	well := root
	well.Path = "/.well-known/oauth-protected-resource/" + strings.TrimLeft(endpoint.Path, "/")
	places = append(places, place{well.String(), resource})
	well.Path = "/.well-known/oauth-protected-resource"
	places = append(places, place{well.String(), root.String()})
	// Servers of the 2025-03-26 spec are their own authorization server.
	issuer, offered := root.String(), false
	for _, p := range places {
		if prm, err := oauthex.GetProtectedResourceMetadata(ctx, p.metadata, p.resource, config.MCPClient); err == nil && prm != nil && len(prm.AuthorizationServers) > 0 {
			issuer, offered = prm.AuthorizationServers[0], true
			break
		}
	}
	asm, err := auth.GetAuthServerMetadata(ctx, issuer, config.MCPClient)
	switch known := err == nil && asm != nil; {
	case known && asm.RegistrationEndpoint == "":
		return config.ErrMCPToken
	case known || offered:
		return config.ErrMCPLogin
	}
	return lang.Errorf("인증 거부 (HTTP 401)")
}
