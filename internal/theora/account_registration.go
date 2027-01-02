package theora

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sync"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

func (a *consoleAPI) listAccounts(r *http.Request) (any, error) {
	list, err := consoleAccounts(r.Context(), a.home, a.profile, a.db)
	if err != nil {
		return nil, err
	}
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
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
		return nil, &apiError{400, lang.Errorf("계정 등록 요청을 확인하세요")}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	p, ok := registry.Find(body.Provider)
	if !ok {
		return nil, &apiError{400, lang.Errorf("알 수 없는 제공자입니다")}
	}
	if p.Transport() == "cli" {
		if body.Key != "" || body.Service != nil {
			return nil, &apiError{400, lang.Errorf("인증 정보는 공식 프로그램에서만 입력하세요")}
		}
		if err = a.loginProgram(r.Context(), dir, p); err != nil {
			return nil, err
		}
	} else {
		err = provider.Join(a.home, dir, func() error { return provider.RegisterKey(r.Context(), dir, p, body.Key, body.Service) })
	}
	if errors.Is(err, provider.ErrEmptyKey) {
		return nil, &apiError{400, err}
	}
	if errors.Is(err, codex.ErrAuthFileInvalid) {
		return nil, &apiError{400, lang.Errorf("provider와 등록할 자격 정보를 확인하세요")}
	}
	if err == nil {
		err = a.accountsChanged()
	}
	return map[string]bool{"ok": true}, err
}

// loginProgram runs the login of an official program. Until it ends, a screen can call it off.
func (a *consoleAPI) loginProgram(parent context.Context, dir string, p codex.Provider) error {
	ctx, login, err := a.beginLogin(parent, p.ID)
	if err != nil {
		return err
	}
	var out io.Writer
	if p.ID == "muse-cli" {
		// The others open a browser, which would hold on to their output after they end.
		out = &printedLogin{api: a, login: login}
	}
	err = provider.Join(a.home, dir, func() error { return provider.Login(ctx, dir, p, nil, out) })
	if err != nil {
		if ctx.Err() != nil {
			err = &apiError{400, lang.Errorf("로그인이 취소됨")}
		} else {
			err = &apiError{400, lang.Errorf("%w · 터미널에서 theora login %s 실행", err, p.ID)}
		}
	}
	login.cancel()
	a.loginMu.Lock()
	a.login = nil
	close(login.done)
	a.loginMu.Unlock()
	a.settingsChanged()
	return err
}

// printedLogin reads the page and the code that a program prints for the person to approve, and shows them on the screens.
type printedLogin struct {
	api   *consoleAPI
	login *accountLogin
	mu    sync.Mutex // Standard output and error are read apart.
	text  []byte
}

var (
	printedPage = regexp.MustCompile(`https://\S+`)
	printedCode = regexp.MustCompile(`(?m)^\s*([A-Z0-9]+-[A-Z0-9]+)\s*$`)
)

func (p *printedLogin) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text = append(p.text, data...)
	page, code := printedPage.Find(p.text), printedCode.FindSubmatch(p.text)
	if page == nil || code == nil {
		return len(data), nil
	}
	p.api.loginMu.Lock()
	shown := p.login.view.URL != ""
	p.login.view.URL, p.login.view.Code = string(page), string(code[1])
	p.api.loginMu.Unlock()
	if !shown {
		p.api.settingsChanged()
	}
	return len(data), nil
}

// accountsChanged settles and binds the roles again, and tells every screen.
func (a *consoleAPI) accountsChanged() error {
	defer a.settingsChanged()
	return a.bindRoles()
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
		return nil, &apiError{400, lang.Errorf("계정 이름을 입력하세요")}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	err = registry.RenameAccount(r.Context(), dir, body.Provider, r.PathValue("account"), *body.Name)
	if errors.Is(err, provider.ErrNoAccount) {
		return nil, &apiError{404, err}
	}
	if errors.Is(err, provider.ErrDuplicateName) || errors.Is(err, provider.ErrReservedName) {
		return nil, &apiError{400, err}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}

func (a *consoleAPI) orderAccounts(r *http.Request) (any, error) {
	var body struct {
		Group    string
		Accounts []string
	}
	if err := decode(r, &body, 64<<10); err != nil {
		return nil, err
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	err = registry.SetAccountOrder(r.Context(), dir, body.Group, body.Accounts)
	if errors.Is(err, provider.ErrInvalidOrder) {
		return nil, &apiError{400, err}
	}
	if err == nil {
		err = a.accountsChanged()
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

// beginLogin makes a login the one that the screens show and can call off. Only one runs at a time.
func (a *consoleAPI) beginLogin(parent context.Context, id string) (context.Context, *accountLogin, error) {
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return nil, nil, err
	}
	if a.login != nil && a.login.view.Error == "" {
		return nil, nil, &apiError{409, lang.Errorf("진행 중인 로그인이 있습니다")}
	}
	ctx, cancel := context.WithCancel(parent)
	a.login = &accountLogin{view: loginView{Provider: id}, cancel: cancel, done: make(chan struct{})}
	return ctx, a.login, nil
}

func (a *consoleAPI) startLogin(r *http.Request) (any, error) {
	var body struct {
		Provider string
		Device   bool
	}
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if !codex.IsSubscription(body.Provider) {
		return nil, &apiError{400, lang.Errorf("구독 로그인을 지원하지 않는 제공자입니다")}
	}
	if body.Device && body.Provider != "codex" {
		return nil, &apiError{400, lang.Errorf("Claude 구독은 브라우저에서 로그인하세요")}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	ctx, login, err := a.beginLogin(a.ctx, body.Provider)
	if err != nil {
		return nil, err
	}
	ready := make(chan loginView, 1)
	go a.runLogin(ctx, dir, body.Device, login, ready)
	select {
	case view := <-ready:
		return view, nil
	case <-login.done:
		a.loginMu.Lock()
		defer a.loginMu.Unlock()
		return login.view, nil
	case <-r.Context().Done():
		login.cancel()
		return nil, r.Context().Err()
	}
}

func (a *consoleAPI) runLogin(ctx context.Context, dir string, device bool, login *accountLogin, ready chan<- loginView) {
	defer login.cancel()
	err := provider.Join(a.home, dir, func() error {
		return provider.LoginSubscription(ctx, dir, login.view.Provider, device, a.providerClient, func(url, code string) error {
			a.loginMu.Lock()
			defer a.loginMu.Unlock()
			login.view.URL, login.view.Code = url, code
			ready <- login.view
			return ctx.Err()
		})
	})
	if err == nil {
		err = a.bindRoles()
	}
	a.loginMu.Lock()
	if err != nil && ctx.Err() == nil {
		login.view.URL, login.view.Code = "", ""
		login.view.Error = loginFailure(err).Error()
	} else {
		a.login = nil
	}
	a.settingsChanged()
	close(login.done)
	a.loginMu.Unlock()
}

func loginFailure(err error) error {
	switch {
	case errors.Is(err, codex.ErrLoginTimeout):
		return lang.Errorf("로그인 시간이 만료되었습니다")
	case errors.Is(err, codex.ErrStateMismatch):
		return lang.Errorf("로그인 요청과 콜백이 일치하지 않습니다")
	}
	if denied, ok := errors.AsType[*codex.ErrProviderDenied](err); ok {
		return denied
	}
	if _, ok := errors.AsType[*codex.ErrProviderRejected](err); ok {
		return lang.Errorf("제공자가 인증 교환을 거부했습니다")
	}
	// Token exchange bodies were handled above; local errors identify the failed operation.
	return err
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

func (a *consoleAPI) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /api/accounts/{account}/name", a.jsonHandler(a.renameAccount))
	mux.HandleFunc("GET /api/accounts", a.jsonHandler(a.listAccounts))
	mux.HandleFunc("POST /api/accounts", a.jsonHandler(a.registerAccount))
	mux.HandleFunc("POST /api/accounts/login", a.jsonHandler(a.startLogin))
	mux.HandleFunc("DELETE /api/accounts/login", a.jsonHandler(a.cancelLogin))
	mux.HandleFunc("PUT /api/accounts/order", a.jsonHandler(a.orderAccounts))
	mux.HandleFunc("POST /api/accounts/refresh", a.jsonHandler(a.refreshAccounts))
	mux.HandleFunc("POST /api/accounts/check-install", a.jsonHandler(a.recheckInstalls))
	mux.HandleFunc("DELETE /api/accounts/{account}", a.jsonHandler(a.logout))
	mux.HandleFunc("POST /api/accounts/console", a.jsonHandler(a.addConsole))
	mux.HandleFunc("DELETE /api/accounts/console/{login}", a.jsonHandler(a.removeConsole))
}

func (a *consoleAPI) addConsole(r *http.Request) (any, error) {
	var body struct {
		Session string `json:"session_key"`
	}
	if decode(r, &body, 64<<10) != nil {
		// JSON decoder errors can include input supplied in place of a field name.
		return nil, &apiError{400, lang.Errorf("콘솔 로그인 등록 요청을 확인하세요")}
	}
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	login, err := provider.RegisterConsole(r.Context(), dir, a.providerClient, body.Session)
	switch {
	case errors.Is(err, provider.ErrEmptyKey):
		return nil, &apiError{400, lang.Errorf("Claude Console의 sessionKey 값을 입력하세요")}
	case errors.Is(err, provider.ErrConsoleNoAPI), errors.Is(err, claude.ErrConsoleSession):
		return nil, &apiError{400, err}
	case err != nil:
		return nil, err
	}
	a.settingsChanged()
	return login, nil
}

func (a *consoleAPI) removeConsole(r *http.Request) (any, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	err = provider.RemoveConsole(r.Context(), dir, r.PathValue("login"))
	if errors.Is(err, provider.ErrNoAccount) {
		return nil, &apiError{404, err}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}
