package theora

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
)

func (a *consoleAPI) listAccounts(r *http.Request) (any, error) {
	return consoleAccounts(r.Context(), a.home, a.profile, a.db)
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
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	p, ok := registry.Find(body.Provider)
	if !ok {
		return nil, &apiError{400, "알 수 없는 제공자입니다"}
	}
	if p.Transport() == "cli" {
		if body.Key != "" || body.Service != nil {
			return nil, &apiError{400, "CLI 인증 정보는 공식 명령에서만 입력하세요"}
		}
		if err = provider.Login(r.Context(), dir, p, nil, nil); err != nil {
			return nil, &apiError{400, err.Error() + " · 터미널에서 theora login " + p.ID + " 실행"}
		}
	} else {
		err = provider.RegisterKey(r.Context(), dir, p, body.Key, body.Service)
	}
	if errors.Is(err, provider.ErrEmptyKey) {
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
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	err = registry.RenameAccount(r.Context(), dir, body.Provider, r.PathValue("account"), *body.Name)
	if errors.Is(err, provider.ErrNoAccount) {
		return nil, &apiError{404, err.Error()}
	}
	if errors.Is(err, provider.ErrDuplicateName) || errors.Is(err, provider.ErrReservedName) {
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
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	err = registry.SetAccountOrder(r.Context(), dir, body.Provider, body.Accounts)
	if errors.Is(err, provider.ErrInvalidOrder) {
		return nil, &apiError{400, err.Error()}
	}
	if err == nil {
		a.settingsChanged()
	}
	return map[string]bool{"ok": true}, err
}
