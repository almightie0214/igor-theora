package main

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"

	"github.com/almightie0214/igor-theora/core/config"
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
func (a *consoleAPI) loginMCP(r *http.Request) (any, error) {
	name := r.PathValue("name")
	servers, _ := config.LoadMCP(a.profile)
	s, ok := servers[name]
	if !ok {
		return nil, &apiError{404, "서버가 없음 · " + name}
	}
	if s.URL == "" || s.Token != "" {
		return nil, &apiError{400, "토큰 없는 주소 서버만 로그인함"}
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
		RedirectURL: redirect, RequestRefreshToken: true, AcceptUnadvertisedIss: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return a.awaitCode(ctx, w, args.URL, page)
		},
		NewTokenSource: func(_ context.Context, c *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			return config.SaveMCPLogin(a.profile, name, c, t)
		},
	})
	if err != nil {
		cancel()
		return nil, err
	}
	a.mcpMu.Lock()
	if old := a.mcpLogging[name]; old != nil {
		old.cancel()
	}
	a.mcpLogging[name] = w
	a.mcpMu.Unlock()
	a.settingsChanged()
	a.wg.Go(func() {
		p := session.ProbeMCP(ctx, name, s, nil, settings.Stall, handler)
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
			return nil, errors.New("인증 서버가 거절함: " + e + " " + q.Get("error_description"))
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
	status, title, text := http.StatusNotFound, "로그인 요청 없음", "콘솔의 MCP 설정에서 로그인을 다시 누르세요."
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
		status, title, text = http.StatusOK, "로그인됨", "이 탭을 닫고 콘솔로 돌아가세요."
		if wait.err != nil {
			status, title, text = http.StatusBadGateway, "로그인 실패", wait.err.Error()
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, `<!doctype html><html lang="ko"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>MCP `+
		title+`</title><main><h1>`+title+`</h1><p>`+html.EscapeString(text)+`</p><p><a href="/settings/mcp">MCP 설정으로</a></p></main></html>`)
}
