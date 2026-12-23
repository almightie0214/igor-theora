package theora

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

// mcpLoginWait is one login between the console's request and the authorization server's redirect.
type mcpLoginWait struct {
	cancel context.CancelFunc
	answer chan url.Values
	done   chan struct{}
	err    error
}

const mcpCallback = "/mcp/oauth/callback"

// loginMCP registers the console as a client, hands the browser the authorization page and
// finishes in the background once the redirect brings the code back to the open console address.
// Waiting for the person has no stall limit; another login, a cancel or an edit of the server ends it.
func (a *consoleAPI) loginMCP(r *http.Request) (any, error) {
	name := r.PathValue("name")
	servers, _ := config.LoadMCP(a.profile)
	s, ok := servers[name]
	if !ok {
		return nil, &apiError{404, lang.Errorf("서버가 없음 · %s", name)}
	}
	if s.URL == "" || s.Token != "" {
		return nil, &apiError{400, lang.Errorf("토큰 없는 주소 서버만 로그인함")}
	}
	settings, err := config.ReadSettings(a.home, sandbox.DefaultStall)
	if err != nil {
		return nil, err
	}
	redirect := consoleOrigin(r) + mcpCallback
	ctx, cancel := context.WithCancel(a.ctx)
	w := &mcpLoginWait{cancel: cancel, answer: make(chan url.Values, 1), done: make(chan struct{})}
	page := make(chan string, 1)
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs: []string{redirect}, ClientName: "Theora", TokenEndpointAuthMethod: "none",
			GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"}}},
		RedirectURL: redirect, RequestRefreshToken: true, AcceptUnadvertisedIss: true, Client: config.MCPClient,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return a.awaitCode(ctx, w, args.URL, page)
		},
		NewTokenSource: func(_ context.Context, c *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			login, err := config.SaveMCPLogin(ctx, a.profile, name, s.URL, c, t, func() bool {
				// Edits stop logins under the console's MCP lock and then wait for the login lock,
				// so a login stopped by an edit never saves and one that saved is handled by the edit.
				a.mcpMu.Lock()
				defer a.mcpMu.Unlock()
				return a.mcpLogging[name] == w
			})
			s.Login = login
			return login.Source(ctx), err
		},
	})
	if err != nil {
		cancel()
		return nil, err
	}
	a.mcpMu.Lock()
	a.stopMCPLogin(name)
	a.mcpLogging[name] = w
	a.mcpMu.Unlock()
	a.settingsChanged()
	a.wg.Go(func() {
		p := session.MCPProbe{Err: authorize(ctx, s.URL, handler)}
		if p.Err == nil {
			p = session.ProbeMCP(ctx, name, s, nil, settings.Stall)
		}
		cancel()
		a.mcpMu.Lock()
		if a.mcpLogging[name] == w {
			delete(a.mcpLogging, name)
			a.mcpTests[name] = mcpTest{launch(s), p}
		}
		a.mcpMu.Unlock()
		w.err = p.Err
		close(w.done)
		a.settingsChanged()
	})
	select {
	case link := <-page:
		return map[string]string{"url": link}, nil
	case <-w.done:
		// The server let the console in without a login.
		return map[string]string{}, w.err
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
}

// authorize logs in from the server's own 401, which names where to log in; another answer needs no login.
func authorize(ctx context.Context, address string, h *auth.AuthorizationCodeHandler) error {
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"theora","version":"1"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(initialize))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := config.MCPClient.Do(req)
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized {
		return h.Authorize(ctx, req, res)
	}
	err = res.Body.Close()
	// The server opened a session for the question; end it as a leaving client does.
	if id := res.Header.Get("Mcp-Session-Id"); id != "" {
		end, _ := http.NewRequestWithContext(ctx, http.MethodDelete, address, nil)
		end.Header.Set("Mcp-Session-Id", id)
		res, endErr := config.MCPClient.Do(end)
		if endErr == nil {
			endErr = res.Body.Close()
		}
		err = errors.Join(err, endErr)
	}
	return err
}

// cancelLoginMCP gives up a pending login; a redirect arriving later finds no login to answer.
func (a *consoleAPI) cancelLoginMCP(r *http.Request) (any, error) {
	a.mcpMu.Lock()
	a.stopMCPLogin(r.PathValue("name"))
	a.mcpMu.Unlock()
	a.settingsChanged()
	return okResult(nil)
}

// stopMCPLogin ends a server's pending login. Callers hold mcpMu.
func (a *consoleAPI) stopMCPLogin(name string) {
	if w := a.mcpLogging[name]; w != nil {
		w.cancel()
		delete(a.mcpLogging, name)
	}
}

// awaitCode registers the request's state so only that redirect can answer it.
func (a *consoleAPI) awaitCode(ctx context.Context, w *mcpLoginWait, link string, page chan<- string) (*auth.AuthorizationResult, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	state := u.Query().Get("state")
	a.mcpMu.Lock()
	a.mcpStates[state] = w
	a.mcpMu.Unlock()
	defer func() {
		a.mcpMu.Lock()
		delete(a.mcpStates, state)
		a.mcpMu.Unlock()
	}()
	page <- link
	select {
	case q := <-w.answer:
		if e := q.Get("error"); e != "" {
			return nil, lang.Errorf("인증 서버가 거절함: %s %s", e, q.Get("error_description"))
		}
		return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// mcpCallbackPage answers the authorization server's redirect. The browser arrives from another
// site, so the strict console cookie is absent; the unguessable state of a pending login stands in for it.
func (a *consoleAPI) mcpCallbackPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mcpMu.Lock()
	wait := a.mcpStates[q.Get("state")]
	a.mcpMu.Unlock()
	l := a.language()
	status, title, text := http.StatusNotFound, l.Say("로그인 요청 없음"), l.Say("콘솔의 MCP 설정에서 로그인을 다시 누르세요.")
	if wait != nil {
		select {
		case wait.answer <- q:
		default:
		}
		select {
		case <-wait.done:
		case <-r.Context().Done():
			return
		}
		status, title, text = http.StatusOK, l.Say("로그인됨"), l.Say("이 탭을 닫고 콘솔로 돌아가세요.")
		if wait.err != nil {
			status, title, text = http.StatusBadGateway, l.Say("로그인 실패"), l.Error(wait.err)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, `<!doctype html><html lang="`+string(l)+`"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>MCP `+
		title+`</title><main><h1>`+title+`</h1><p>`+html.EscapeString(text)+`</p><p><a href="/settings/mcp">`+l.Say("MCP 설정으로")+`</a></p></main></html>`)
}
