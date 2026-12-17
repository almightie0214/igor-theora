package theora

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

func (a *consoleAPI) listAccounts(*http.Request) (any, error) {
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	list, err := consoleAccounts(a.home, a.profile, a.db)
	if err != nil {
		return nil, err
	}
	if a.login != nil {
		list.Login = new(a.login.view)
	}
	return list, nil
}

func (a *consoleAPI) registerAccount(r *http.Request) (any, error) {
	var body struct {
		Provider string
		Key      string
		Service  json.RawMessage `json:"service_account"`
	}
	if decode(r, &body, 64<<10) != nil {
		// JSON decoder errors can include input supplied in place of a field name.
		return nil, &apiError{400, "계정 등록 요청을 확인하세요"}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	err = provider.RegisterKey(r.Context(), dir, body.Provider, body.Key, body.Service)
	if errors.Is(err, provider.ErrEmptyKey) || errors.Is(err, provider.ErrDuplicateName) {
		return nil, &apiError{400, err.Error()}
	}
	if errors.Is(err, codex.ErrAuthFileInvalid) {
		return nil, &apiError{400, "provider와 등록할 자격 정보를 확인하세요"}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}

func (a *consoleAPI) renameAccount(r *http.Request) (any, error) {
	var body struct {
		Provider string
		Name     *string
	}
	if err := decode(r, &body, 64<<10); err != nil {
		return nil, err
	}
	if body.Name == nil {
		return nil, &apiError{400, "계정 이름을 입력하세요"}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	err = provider.RenameAccount(r.Context(), dir, body.Provider, r.PathValue("account"), *body.Name)
	if errors.Is(err, provider.ErrNoAccount) {
		return nil, &apiError{404, err.Error()}
	}
	if errors.Is(err, provider.ErrDuplicateName) {
		return nil, &apiError{400, err.Error()}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}

func (a *consoleAPI) orderAccounts(r *http.Request) (any, error) {
	var body struct {
		Provider string
		Accounts []string
	}
	if err := decode(r, &body, 64<<10); err != nil {
		return nil, err
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	err = provider.SetAccountOrder(r.Context(), dir, body.Provider, body.Accounts)
	if errors.Is(err, provider.ErrInvalidOrder) {
		return nil, &apiError{400, err.Error()}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}

type loginView struct {
	Provider string `json:"provider"`
	URL      string `json:"url,omitempty"`
	Code     string `json:"code,omitempty"`
	Error    string `json:"error,omitempty"`
}

type accountLogin struct {
	view   loginView
	cancel context.CancelFunc
	done   chan struct{}
}

func (a *consoleAPI) startLogin(r *http.Request) (any, error) {
	var body struct{ Provider string }
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if p, ok := codex.ProviderByID(body.Provider); !ok || p.KeyOnly {
		return nil, &apiError{400, "구독 로그인을 지원하지 않는 provider"}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.loginMu.Lock()
	if err := a.ctx.Err(); err != nil {
		a.loginMu.Unlock()
		return nil, err
	}
	if a.login != nil && a.login.view.Error == "" {
		a.loginMu.Unlock()
		return nil, &apiError{409, "진행 중인 로그인이 있습니다"}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	login := &accountLogin{view: loginView{Provider: body.Provider}, cancel: cancel, done: make(chan struct{})}
	a.login = login
	a.loginMu.Unlock()
	ready := make(chan loginView, 1)
	go a.runLogin(ctx, dir, body.Provider, login, ready)
	select {
	case view := <-ready:
		return view, nil
	case <-login.done:
		a.loginMu.Lock()
		defer a.loginMu.Unlock()
		return login.view, nil
	case <-r.Context().Done():
		cancel()
		return nil, r.Context().Err()
	}
}

func (a *consoleAPI) runLogin(ctx context.Context, dir, name string, login *accountLogin, ready chan<- loginView) {
	defer login.cancel()
	err := provider.LoginSubscription(ctx, dir, name, a.providerClient, func(url, code string) error {
		a.loginMu.Lock()
		defer a.loginMu.Unlock()
		login.view.URL, login.view.Code = url, code
		ready <- login.view
		return ctx.Err()
	})
	a.loginMu.Lock()
	if err != nil && ctx.Err() == nil {
		login.view.URL, login.view.Code = "", ""
		login.view.Error = loginFailure(err)
	} else {
		a.login = nil
	}
	a.settingsChanged()
	close(login.done)
	a.loginMu.Unlock()
}

func loginFailure(err error) string {
	switch {
	case errors.Is(err, codex.ErrLoginTimeout), errors.Is(err, codex.ErrDeviceExpired):
		return "로그인 시간이 만료되었습니다"
	case errors.Is(err, codex.ErrStateMismatch):
		return "로그인 요청과 콜백이 일치하지 않습니다"
	case errors.Is(err, codex.ErrDeviceDenied):
		return "로그인 요청이 거부되었습니다"
	}
	if denied, ok := errors.AsType[*codex.ErrProviderDenied](err); ok {
		return denied.Error()
	}
	if _, ok := errors.AsType[*codex.ErrProviderRejected](err); ok {
		return "provider가 인증 교환을 거부했습니다"
	}
	// Token exchange bodies were handled above; local errors identify the failed operation.
	return err.Error()
}

func (a *consoleAPI) stopLogin() {
	a.loginMu.Lock()
	login := a.login
	if login != nil {
		login.cancel()
	}
	a.loginMu.Unlock()
	if login == nil {
		return
	}
	<-login.done
	a.loginMu.Lock()
	if a.login == login {
		a.login = nil
		a.settingsChanged()
	}
	a.loginMu.Unlock()
}

func (a *consoleAPI) cancelLogin(r *http.Request) (any, error) {
	if failed := r.URL.Query().Get("failed"); failed != "" {
		// Dismissing a displayed error must not cancel a newer login in another tab.
		a.loginMu.Lock()
		defer a.loginMu.Unlock()
		if a.login != nil && a.login.view.Provider == failed && a.login.view.Error != "" {
			a.login = nil
			a.settingsChanged()
		}
	} else {
		a.stopLogin()
	}
	return map[string]bool{"ok": true}, nil
}
